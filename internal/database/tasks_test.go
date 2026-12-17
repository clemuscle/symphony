package database_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	. "github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/database/dbtest"
)

func TestTasksPostgres(t *testing.T) {
	db := dbtest.Open(t)
	task := &Task{
		Kind: "create_project", Resource: "pg-test-" + time.Now().Format("150405.000"),
		Status: TaskPending, Steps: []string{"un", "deux"},
		Params: json.RawMessage(`{"name":"x"}`), CreatedBy: "bob",
	}
	if err := db.CreateTask(task); err != nil {
		t.Fatal(err)
	}

	// Mise à jour sans attente (wait NULL), puis avec, puis fin
	task.Status, task.Step, task.Detail = TaskRunning, 1, "création du repo"
	task.Result = json.RawMessage(`{"repo":{"path":"root/x"}}`)
	if err := db.UpdateTask(task); err != nil {
		t.Fatalf("mise à jour sans attente : %v", err)
	}
	task.Wait = &TaskWait{CIProvider: "gitlab-ci", Repo: "root/x", Since: time.Now()}
	if err := db.UpdateTask(task); err != nil {
		t.Fatalf("mise à jour avec attente : %v", err)
	}
	got, err := db.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Step != 1 || got.Detail != "création du repo" || got.Wait == nil || got.Wait.Repo != "root/x" ||
		!jsonEqual(got.Params, `{"name":"x"}`) || len(got.Steps) != 2 {
		t.Errorf("relu : %+v (params %s, wait %+v)", got, got.Params, got.Wait)
	}
	var result map[string]any
	if json.Unmarshal(got.Result, &result) != nil || result["repo"] == nil {
		t.Errorf("résultat relu : %s", got.Result)
	}

	unfinished, err := db.ListTasks(TaskFilter{Resource: task.Resource, Unfinished: true})
	if err != nil || len(unfinished) != 1 {
		t.Fatalf("non terminées : %v, %v", unfinished, err)
	}

	now := time.Now()
	task.Status, task.Wait, task.FinishedAt = TaskSuccess, nil, &now
	if err := db.UpdateTask(task); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetTask(task.ID); got.Wait != nil || !got.Finished() || got.FinishedAt == nil {
		t.Errorf("terminée : %+v", got)
	}
	if unfinished, _ := db.ListTasks(TaskFilter{Resource: task.Resource, Unfinished: true}); len(unfinished) != 0 {
		t.Errorf("tâche finie encore listée en cours")
	}
	if _, err := db.GetTask(-1); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("tâche absente : %v", err)
	}
}

func jsonEqual(raw json.RawMessage, want string) bool {
	var a, b any
	return json.Unmarshal(raw, &a) == nil && json.Unmarshal([]byte(want), &b) == nil &&
		string(must(json.Marshal(a))) == string(must(json.Marshal(b)))
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
