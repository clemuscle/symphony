// Package tasks exécute les opérations longues de Symphony (créer un projet,
// déployer, supprimer, lancer une action Day-2) comme des tâches suivies :
// PENDING → RUNNING → SUCCESS | FAILED.
//
// Une tâche est une suite d'étapes. Après chaque étape, et à chaque résultat
// intermédiaire (Exec.Set), son état est enregistré en base : au redémarrage
// de Symphony, les tâches non terminées reprennent à l'étape où elles étaient.
// Une étape peut attendre la fin d'une pipeline CI sans occuper de goroutine :
// la tâche est mise en attente, puis relancée par un webhook entrant
// (PipelineEvent) ou, à défaut, par le sondage périodique du provider CI.
// Elle peut de même attendre une approbation (Exec.WaitApproval), levée par
// Decide.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/provider"
)

// Store : persistance des tâches (database.DB, ou un faux en test)
type Store interface {
	CreateTask(t *database.Task) error
	UpdateTask(t *database.Task) error
	GetTask(id int64) (*database.Task, error)
	ListTasks(f database.TaskFilter) ([]database.Task, error)
}

// Step : une étape d'une tâche. Run doit pouvoir être rejouée : après un
// redémarrage, l'étape interrompue est relancée depuis le début (les
// résultats déjà enregistrés avec Exec.Set permettent de sauter ce qui est fait).
type Step struct {
	Label string
	Run   func(ctx context.Context, x *Exec) error
}

// WithParams : une étape qui reçoit les paramètres de sa tâche, décodés en P
func WithParams[P any](run func(ctx context.Context, x *Exec, p P) error) func(context.Context, *Exec) error {
	return func(ctx context.Context, x *Exec) error {
		var p P
		if err := x.Params(&p); err != nil {
			return err
		}
		return run(ctx, x, p)
	}
}

// Definition : un type de tâche et ses étapes
type Definition struct {
	Kind  string
	Steps []Step
}

type Runner struct {
	store Store
	// ci : le provider CI d'id donné, résolu à chaque appel (la configuration
	// peut changer)
	ci  func(id string) (provider.CIProvider, error)
	hub *Hub

	defs  map[string]Definition
	queue *queue

	submitMu sync.Mutex // une tâche active par ressource : vérifier puis créer d'un bloc

	mu     sync.Mutex     // une transition d'état à la fois (worker, webhook, sondage)
	active map[int64]bool // tâches en cours d'exécution par un worker

	// PollInterval : sondage des pipelines attendues (filet de sécurité des webhooks)
	PollInterval time.Duration
	// WaitTimeout : au-delà, une pipeline attendue est considérée perdue
	WaitTimeout time.Duration
	// ApprovalTimeout : au-delà, une approbation attendue expire (la tâche
	// échoue et libère le projet)
	ApprovalTimeout time.Duration

	hooks   Hooks
	started bool // types et hooks se déclarent avant Start
}

// Hooks : ce que le moteur signale à l'application (chacun facultatif)
type Hooks struct {
	// OnFinish : une tâche se termine (audit des échecs, notifications…)
	OnFinish func(t database.Task)
	// OnApprovalWait : une tâche se met à attendre une approbation
	OnApprovalWait func(t database.Task)
	// OnDecision : un lead a décidé d'une approbation (Decide)
	OnDecision func(t database.Task, d Decision)
}

func NewRunner(store Store, ci func(id string) (provider.CIProvider, error)) *Runner {
	return &Runner{
		store:           store,
		ci:              ci,
		hub:             NewHub(),
		defs:            map[string]Definition{},
		queue:           newQueue(),
		active:          map[int64]bool{},
		PollInterval:    15 * time.Second,
		WaitTimeout:     time.Hour,
		ApprovalTimeout: 24 * time.Hour,
	}
}

// Register déclare un type de tâche, avant Start
func (r *Runner) Register(def Definition) {
	r.mustNotBeStarted()
	r.defs[def.Kind] = def
}

// SetHooks déclare les hooks, avant Start
func (r *Runner) SetHooks(h Hooks) {
	r.mustNotBeStarted()
	r.hooks = h
}

func (r *Runner) mustNotBeStarted() {
	if r.started {
		panic("tâches : types et hooks se déclarent avant Start")
	}
}

// Hub : abonnements aux changements de tâches (Server-Sent Events)
func (r *Runner) Hub() *Hub { return r.hub }

// BusyError : une tâche est déjà en cours sur la ressource (une seule
// opération à la fois par projet)
type BusyError struct{ Active database.Task }

func (e *BusyError) Error() string {
	if e.Active.AwaitingApproval() {
		return fmt.Sprintf("%s : tâche #%d en attente d'approbation (la décider ou la retirer d'abord)", e.Active.Resource, e.Active.ID)
	}
	return fmt.Sprintf("%s : tâche #%d (%s) déjà en cours", e.Active.Resource, e.Active.ID, e.Active.Kind)
}

// Submit enregistre une tâche et la met en file ; elle s'exécute en
// arrière-plan. *BusyError si une tâche est déjà en cours sur resource.
func (r *Runner) Submit(kind, resource string, params any, user string) (*database.Task, error) {
	r.submitMu.Lock()
	defer r.submitMu.Unlock()
	active, err := r.Active(resource)
	if err != nil {
		return nil, err
	}
	if active != nil {
		return nil, &BusyError{Active: *active}
	}
	def, ok := r.defs[kind]
	if !ok {
		return nil, fmt.Errorf("type de tâche inconnu: %s", kind)
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("paramètres de la tâche: %w", err)
	}
	labels := make([]string, len(def.Steps))
	for i, s := range def.Steps {
		labels[i] = s.Label
	}
	t := &database.Task{
		Kind:      kind,
		Resource:  resource,
		Status:    database.TaskPending,
		Steps:     labels,
		Params:    raw,
		Result:    json.RawMessage("{}"),
		CreatedBy: user,
	}
	if err := r.store.CreateTask(t); err != nil {
		return nil, fmt.Errorf("enregistrement de la tâche: %w", err)
	}
	r.hub.Publish(*t)
	r.enqueue(t.ID)
	return t, nil
}

// Active renvoie la tâche non terminée sur resource, s'il y en a une : une
// seule opération à la fois par projet
func (r *Runner) Active(resource string) (*database.Task, error) {
	tasks, err := r.store.ListTasks(database.TaskFilter{Resource: resource, Unfinished: true})
	if err != nil || len(tasks) == 0 {
		return nil, err
	}
	return &tasks[0], nil
}

// Start reprend les tâches interrompues, lance les workers et le sondage des
// pipelines. Rend la main aussitôt ; ctx arrête tout.
func (r *Runner) Start(ctx context.Context, workers int) {
	r.StartWorkers(ctx, workers)
	unfinished, err := r.store.ListTasks(database.TaskFilter{Unfinished: true})
	if err != nil {
		slog.Error("tâches : reprise impossible", "error", err)
	}
	for _, t := range unfinished {
		if t.Wait == nil {
			slog.Info("tâche reprise", "id", t.ID, "kind", t.Kind, "resource", t.Resource, "step", t.Step)
			r.enqueue(t.ID)
		}
	}
	go r.poll(ctx)
}

// StartWorkers lance seulement les workers : ni reprise des tâches en base,
// ni sondage (tests qui partagent une base avec d'autres)
func (r *Runner) StartWorkers(ctx context.Context, workers int) {
	r.started = true
	for i := 0; i < workers; i++ {
		go r.worker(ctx)
	}
}

func (r *Runner) enqueue(id int64) { r.queue.push(id) }

func (r *Runner) worker(ctx context.Context) {
	for {
		id, ok := r.queue.pop(ctx)
		if !ok {
			return
		}
		r.execute(ctx, id)
	}
}

// queue : file des tâches à exécuter, sans limite (l'appelant ne bloque
// jamais), partagée par les workers
type queue struct {
	mu    sync.Mutex
	ids   []int64
	ready chan struct{} // un jeton : la file n'est peut-être pas vide
}

func newQueue() *queue { return &queue{ready: make(chan struct{}, 1)} }

func (q *queue) push(id int64) {
	q.mu.Lock()
	q.ids = append(q.ids, id)
	q.mu.Unlock()
	q.signal()
}

func (q *queue) signal() {
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *queue) pop(ctx context.Context) (int64, bool) {
	for {
		q.mu.Lock()
		if len(q.ids) > 0 {
			id := q.ids[0]
			q.ids = q.ids[1:]
			more := len(q.ids) > 0
			q.mu.Unlock()
			if more {
				q.signal() // un autre worker prend la suivante
			}
			return id, true
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return 0, false
		case <-q.ready:
		}
	}
}

// execute fait avancer la tâche id jusqu'à sa fin ou jusqu'à une attente
func (r *Runner) execute(ctx context.Context, id int64) {
	r.mu.Lock()
	if r.active[id] {
		r.mu.Unlock()
		return
	}
	r.active[id] = true
	t, err := r.store.GetTask(id)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.active, id)
		r.mu.Unlock()
	}()
	if err != nil {
		slog.Error("tâche illisible", "id", id, "error", err)
		return
	}
	if t.Finished() || t.Wait != nil {
		return
	}

	def, ok := r.defs[t.Kind]
	if !ok {
		r.finish(t, fmt.Errorf("type de tâche inconnu: %s", t.Kind))
		return
	}
	if t.Status == database.TaskPending {
		t.Status = database.TaskRunning
		r.save(t)
	}

	x, err := newExec(r, t)
	if err != nil {
		r.finish(t, err)
		return
	}
	for t.Step < len(def.Steps) {
		err := runStep(ctx, def.Steps[t.Step], x)
		if ctx.Err() != nil {
			return // arrêt de Symphony : la tâche reprendra à cette étape
		}
		if err != nil {
			r.finish(t, err)
			return
		}
		if x.wait != nil {
			r.mu.Lock() // un webhook arrivé juste après voit l'attente enregistrée
			t.Wait, x.wait = x.wait, nil
			t.Detail = "en attente de la pipeline"
			if t.Wait.Approval {
				t.Detail = "en attente d'approbation"
			}
			r.save(t)
			r.mu.Unlock()
			if t.Wait.Approval && r.hooks.OnApprovalWait != nil {
				r.hooks.OnApprovalWait(*t)
			}
			return
		}
		t.Step++
		t.Detail = ""
		r.save(t)
	}
	r.finish(t, nil)
}

// runStep exécute une étape ; une panique devient une erreur de la tâche
func runStep(ctx context.Context, s Step, x *Exec) (err error) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("panique dans une tâche", "step", s.Label, "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("erreur interne à l'étape %q", s.Label)
		}
	}()
	return s.Run(ctx, x)
}

// save enregistre la tâche et la publie aux abonnés. Le worker qui exécute une
// tâche est seul à la modifier ; une tâche en attente n'est modifiée que sous r.mu.
func (r *Runner) save(t *database.Task) {
	if err := r.store.UpdateTask(t); err != nil {
		// Les abonnés ne voient pas un état que la base n'a pas
		slog.Error("enregistrement de la tâche", "id", t.ID, "error", err)
		return
	}
	r.hub.Publish(*t)
}

// finish termine la tâche : SUCCESS si err est nil, FAILED sinon
func (r *Runner) finish(t *database.Task, err error) {
	now := time.Now()
	t.FinishedAt = &now
	t.Wait = nil
	if err != nil {
		t.Status = database.TaskFailed
		t.Error = err.Error()
		slog.Warn("tâche échouée", "id", t.ID, "kind", t.Kind, "resource", t.Resource, "error", err)
	} else {
		t.Status = database.TaskSuccess
		t.Detail = ""
		slog.Info("tâche terminée", "id", t.ID, "kind", t.Kind, "resource", t.Resource)
	}
	r.save(t)
	if r.hooks.OnFinish != nil {
		r.hooks.OnFinish(*t)
	}
}

// ─── Attente de pipelines ────────────────────────────────────────────────────

// PipelineEvent signale l'état d'une pipeline (webhook ou sondage) : les
// tâches qui l'attendent avancent. Une tâche qui attend « la prochaine
// pipeline » du repo (PipelineID vide) s'attache à celle-ci.
func (r *Runner) PipelineEvent(repo, pipelineID, status, webURL string) {
	r.mu.Lock()
	waiting, err := r.waiting()
	var resume []int64
	for i := range waiting {
		t := &waiting[i]
		w := t.Wait
		if w.Approval || w.Repo != repo || (w.PipelineID != "" && w.PipelineID != pipelineID) {
			continue
		}
		if w.PipelineID == pipelineID && w.Status == status {
			continue // déjà connu (webhook puis sondage, ou l'inverse)
		}
		w.PipelineID, w.Status = pipelineID, status
		if webURL != "" {
			w.WebURL = webURL
		}
		t.Detail = fmt.Sprintf("pipeline #%s : %s", pipelineID, status)
		done, ok := provider.PipelineDone(status)
		switch {
		case !done:
			r.save(t)
		case ok:
			t.Wait = nil
			t.Step++
			r.save(t)
			resume = append(resume, t.ID)
		default:
			r.finish(t, fmt.Errorf("pipeline #%s terminée en %s", pipelineID, status))
		}
	}
	r.mu.Unlock()
	if err != nil {
		slog.Warn("tâches : événement de pipeline ignoré", "repo", repo, "error", err)
	}
	for _, id := range resume {
		r.enqueue(id)
	}
}

func (r *Runner) waiting() ([]database.Task, error) {
	unfinished, err := r.store.ListTasks(database.TaskFilter{Unfinished: true})
	if err != nil {
		return nil, err
	}
	var waiting []database.Task
	for _, t := range unfinished {
		if t.Wait != nil {
			waiting = append(waiting, t)
		}
	}
	return waiting, nil
}

// poll interroge le provider CI pour les pipelines attendues : rattrape un
// webhook perdu, et suffit seul quand la CI n'envoie pas de webhooks
func (r *Runner) poll(ctx context.Context) {
	ticker := time.NewTicker(r.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.pollOnce()
		}
	}
}

// pollOnce fait un tour de sondage
func (r *Runner) pollOnce() {
	r.mu.Lock()
	waiting, err := r.waiting()
	r.mu.Unlock()
	if err != nil {
		slog.Warn("tâches : sondage impossible", "error", err)
		return
	}
	for i := range waiting {
		t := &waiting[i]
		w := t.Wait
		if w.Approval {
			if time.Since(w.Since) > r.ApprovalTimeout {
				r.expire(t.ID, fmt.Errorf("aucune décision après %s : approbation expirée", r.ApprovalTimeout))
			}
			continue
		}
		p, err := r.findPipeline(w)
		if err != nil {
			slog.Warn("tâches : sondage de pipeline", "id", t.ID, "repo", w.Repo, "error", err)
		}
		if p != nil {
			r.PipelineEvent(w.Repo, p.ID, p.Status, p.WebURL)
			if done, _ := provider.PipelineDone(p.Status); done {
				continue
			}
		}
		if time.Since(w.Since) > r.WaitTimeout {
			msg := "aucune pipeline n'a démarré"
			if w.PipelineID != "" {
				msg = fmt.Sprintf("pipeline #%s toujours %s", w.PipelineID, w.Status)
			}
			r.expire(t.ID, fmt.Errorf("%s après %s", msg, r.WaitTimeout))
		}
	}
}

// expire fait échouer la tâche id si elle attend toujours
func (r *Runner) expire(id int64, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if fresh, gerr := r.store.GetTask(id); gerr == nil && fresh.Wait != nil && !fresh.Finished() {
		r.finish(fresh, err)
	}
}

// ─── Approbations ────────────────────────────────────────────────────────────

// ErrNotAwaitingApproval : la tâche n'attend pas (ou plus) d'approbation
var ErrNotAwaitingApproval = errors.New("la tâche n'attend pas d'approbation")

// Decision : l'accord ou le refus d'une tâche en attente, enregistré dans
// son résultat « approval »
type Decision struct {
	Approved bool      `json:"approved"`
	By       string    `json:"by"`
	At       time.Time `json:"at"`
	Comment  string    `json:"comment,omitempty"`
}

// Decide lève l'attente d'approbation de la tâche id : approuvée, elle
// reprend à l'étape suivante ; refusée, elle échoue. Les droits sont
// vérifiés par l'appelant.
func (r *Runner) Decide(id int64, d Decision) (*database.Task, error) {
	r.mu.Lock()
	t, err := r.store.GetTask(id)
	if err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if !t.AwaitingApproval() {
		r.mu.Unlock()
		return nil, ErrNotAwaitingApproval
	}
	result, err := decodeResults(t.Result)
	if err == nil {
		err = result.set(t, ResultApproval, d)
	}
	if err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if !d.Approved {
		reason := "refusé par " + d.By
		if d.Comment != "" {
			reason += " : " + d.Comment
		}
		r.finish(t, errors.New(reason))
		r.mu.Unlock()
	} else {
		t.Wait = nil
		t.Step++
		t.Detail = "approuvé par " + d.By
		r.save(t)
		r.mu.Unlock()
		r.enqueue(t.ID)
	}
	if r.hooks.OnDecision != nil {
		r.hooks.OnDecision(*t, d)
	}
	return t, nil
}

// findPipeline : la pipeline attendue, ou la plus récente du repo créée après
// le début de l'attente (une minute de marge pour les horloges)
func (r *Runner) findPipeline(w *database.TaskWait) (*provider.Pipeline, error) {
	ci, err := r.ci(w.CIProvider)
	if err != nil {
		return nil, err
	}
	if w.PipelineID != "" {
		return ci.GetPipeline(w.Repo, w.PipelineID)
	}
	list, err := ci.ListPipelines(w.Repo, 5)
	if err != nil {
		return nil, err
	}
	for _, p := range list { // les plus récentes d'abord
		if !p.CreatedAt.Before(w.Since.Add(-time.Minute)) {
			return &p, nil
		}
	}
	return nil, nil
}

// ─── Exec : ce qu'une étape voit de sa tâche ────────────────────────────────

type Exec struct {
	r      *Runner
	t      *database.Task
	result results
	wait   *database.TaskWait
}

func newExec(r *Runner, t *database.Task) (*Exec, error) {
	result, err := decodeResults(t.Result)
	if err != nil {
		return nil, err
	}
	return &Exec{r: r, t: t, result: result}, nil
}

// results : les résultats d'une tâche, par clé (Task.Result décodé)
type results map[string]json.RawMessage

func decodeResults(raw json.RawMessage) (results, error) {
	r := results{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, fmt.Errorf("résultats de la tâche illisibles: %w", err)
		}
	}
	return r, nil
}

// set enregistre v sous key et réécrit t.Result
func (r results) set(t *database.Task, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("résultat %s de la tâche : %w", key, err)
	}
	r[key] = raw
	all, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("résultats de la tâche : %w", err)
	}
	t.Result = all
	return nil
}

// ResultApproval : résultat où Decide enregistre la décision d'un lead
const ResultApproval = "approval"

// DecisionOf : la décision prise sur la tâche, nil sans décision
func DecisionOf(t database.Task) *Decision {
	r, err := decodeResults(t.Result)
	if err != nil {
		return nil
	}
	var d Decision
	if raw, ok := r[ResultApproval]; !ok || json.Unmarshal(raw, &d) != nil {
		return nil
	}
	return &d
}

// Task : copie de la tâche (id, ressource, auteur…)
func (x *Exec) Task() database.Task { return *x.t }

// Params décode les paramètres donnés à Submit
func (x *Exec) Params(v any) error {
	if err := json.Unmarshal(x.t.Params, v); err != nil {
		return fmt.Errorf("paramètres de la tâche illisibles: %w", err)
	}
	return nil
}

// Get lit un résultat enregistré par une étape (ou avant un redémarrage)
func (x *Exec) Get(key string, v any) bool {
	raw, ok := x.result[key]
	if !ok {
		return false
	}
	if err := json.Unmarshal(raw, v); err != nil {
		slog.Error("résultat de tâche illisible", "id", x.t.ID, "key", key, "error", err)
		return false
	}
	return true
}

// Set enregistre un résultat tout de suite : si Symphony s'arrête ensuite,
// l'étape rejouée le retrouve avec Get et ne refait pas ce qui est fait.
// Les résultats sont renvoyés par l'API : pas de secret.
func (x *Exec) Set(key string, v any) {
	if err := x.result.set(x.t, key, v); err != nil {
		slog.Error("résultat de tâche", "id", x.t.ID, "key", key, "error", err)
		return
	}
	x.r.mu.Lock()
	x.r.save(x.t)
	x.r.mu.Unlock()
}

// Progress décrit l'avancement de l'étape en cours (affiché dans l'UI)
func (x *Exec) Progress(format string, args ...any) {
	detail := fmt.Sprintf(format, args...)
	if detail == x.t.Detail {
		return
	}
	x.t.Detail = detail
	x.r.mu.Lock()
	x.r.save(x.t)
	x.r.mu.Unlock()
}

// WaitPipeline termine l'étape en attente d'une pipeline : la tâche reprend à
// l'étape suivante quand elle réussit, échoue si elle échoue. pipelineID vide :
// la prochaine pipeline du repo créée après since.
func (x *Exec) WaitPipeline(ciProvider, repo, pipelineID, webURL string, since time.Time) {
	x.wait = &database.TaskWait{
		CIProvider: ciProvider,
		Repo:       repo,
		PipelineID: pipelineID,
		WebURL:     webURL,
		Since:      since,
	}
}

// WaitApproval termine l'étape en attente d'une approbation : la tâche
// reprend à l'étape suivante quand Decide l'approuve, échoue sinon
func (x *Exec) WaitApproval() {
	x.wait = &database.TaskWait{Approval: true, Since: time.Now()}
}

// IsNotFound : la tâche n'existe pas
func IsNotFound(err error) bool { return errors.Is(err, database.ErrTaskNotFound) }
