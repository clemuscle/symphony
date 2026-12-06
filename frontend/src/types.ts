// Types des réponses de l'API de Symphony (clés JSON en snake_case, comme les
// tags json des structs Go)

export type Role = '' | 'viewer' | 'developer' | 'lead' | 'admin'

export interface User {
  subject: string
  name: string
  email: string
  groups: string[] | null
  teams: string[] // groupes qui ne donnent pas de rôle
  role: Role
}

export interface Me {
  auth_enabled: boolean
  user: User | null
}

export interface Link { title: string; url: string; icon: string }

export interface ActionInput {
  id: string
  label: string
  type: string // string, integer…
  required: boolean
  default?: string
  options?: string[]
  min?: number
  max?: number
}

export interface Action {
  name: string
  description: string
  webhook_url?: string
  ci_provider?: string
  pipeline?: string
  inputs: ActionInput[] | null
}

// Fiche catalogue d'un projet (catalog-info.yaml de son repo)
export interface Service {
  api_version: string
  kind: string
  metadata: {
    name: string
    description?: string
    owner: string
    team: { name: string; slack: string; email: string }
    tags: string[] | null
    tier: string
    lifecycle: string
    labels?: Record<string, string>
    annotations?: Record<string, string> // de la fiche Backstage (symphony.io/… et autres)
  }
  spec: {
    type: string
    system?: string
    language: string
    version: string
    repo: string
    registry: string
    docs: string
    links: Link[] | null
    actions: Action[] | null
    dependencies: { service: string; type: string }[] | null
    slo: { availability: string; latency_p99: string; error_budget: string }
    environments: { name: string; url: string; type: string; env?: Record<string, string> }[] | null
  }
}

export interface Environment {
  name: string
  runtime: string // runtime du projet dans cet environnement
  protected: boolean // promotion seulement
  approval?: '' | 'none' | 'lead' // lead : la demande d'un developer attend un lead de l'équipe
}

export interface Project {
  id: number
  name: string
  description: string
  language: string
  type: string
  port: number
  namespace: string
  scm_provider: string
  ci_provider: string
  registry_provider: string
  runtime_provider: string
  repo_path: string
  repo_url: string
  registry_url: string
  stack: string
  stack_parameters: Record<string, ParamValue> // valeurs des paramètres de la stack, à la création
  team: string
  created_by: string // « découverte » pour un projet découvert
  created_at: string
  branch: string // branche par défaut du repo
  discovered_from: string // source de la découverte (<scm>/<groupe>) ; vide : créé par Symphony
  deleting?: boolean
  service: Service | null // fiche catalogue, absente si le repo n'en a pas
  environments: Environment[] // vide : pas d'environnements configurés
  platform: string // forge du repo (gitlab, github)
  links: { repo: string; pipelines?: string; fiche?: string } // pages du projet dans sa forge
}

// Un provider en place (GET /api/v1/providers, par section)
export interface ProviderInfo {
  id: string
  type: string // gitlab, argocd, docker…
  platform?: string // forge d'un SCM, d'un CI ou d'un registry
  default: boolean
}

// Stack : modèle de projet, du repo de l'entreprise ou du catalogue officiel
export interface Stack {
  id: string
  name: string
  description: string
  icon: string
  language: string
  type: string
  // Providers résolus (ceux par défaut si la stack n'en désigne pas)
  scm_provider: string
  ci_provider: string
  registry_provider: string
  runtime_provider: string
  official: boolean
  repo?: string
  branch?: string
  ci_template: string
  environments?: Record<string, string>
  parameters: StackParameter[]
  schema: Record<string, unknown> // JSON Schema des paramètres, appliqué par l'API
  kubernetes?: { helm?: string; kustomize?: string }
  files?: { path: string; when: Record<string, ParamValue | ParamValue[]> }[] // fichiers sous condition
  // Infra : manifests d'opérateurs appliqués avec le service (Kubernetes)
  infra?: { kubernetes: string; env?: Record<string, { secret: string; key: string }> }
}

export type ParamValue = string | number | boolean

// Un champ du formulaire d'une stack
export interface StackParameter {
  name: string
  title: string
  description?: string
  type: 'string' | 'number' | 'boolean' | 'choice'
  choices?: string[]
  default?: ParamValue
  required?: boolean
  // Le paramètre n'existe que si ces paramètres ont ces valeurs (ou l'une
  // d'une liste)
  when?: Record<string, ParamValue | ParamValue[]>
  locked?: boolean
}

export interface Deployment {
  id: string
  name: string // nom du déploiement : <projet>-<environnement>
  project: string
  environment: string // vide : sans environnement
  image: string
  status: string // running, deploying, stopped, error
  url: string
  port: number
  created_at: string
  provider: string // runtime qui porte le déploiement
  sync?: string // Argo CD : Synced, OutOfSync
  health?: string // Argo CD : Healthy, Progressing, Degraded…
  infra?: { kind: string; name: string; health: string }[] // objets de l'infra de la stack
}

export interface Pipeline {
  id: string
  status: string
  web_url: string
  ref: string
  created_at: string
  finished_at: string | null
}

export type TaskStatus = 'PENDING' | 'RUNNING' | 'SUCCESS' | 'FAILED'

export interface Task {
  id: number
  kind: string
  resource: string
  status: TaskStatus
  steps: string[]
  step: number
  detail: string
  result: TaskResult | null
  error?: string
  wait?: { approval?: boolean; web_url?: string } | null // approbation ou pipeline attendue
  created_by: string
  created_at: string
  updated_at: string
  finished_at?: string | null
}

// Résultats d'une tâche de déploiement : sa cible (posée dès la première
// étape) et la décision d'un lead
export interface DeployTarget {
  environment?: string
  image?: string
  origin?: ReleaseOrigin
  promoted_from?: string
  approval?: boolean // l'environnement demande l'accord d'un lead
}

export interface Decision { approved: boolean; by: string; at: string; comment?: string }

// Résultats d'une tâche (clés : constantes Result* de internal/workflows,
// et approval de internal/tasks), ceux que l'interface lit
export interface TaskResult {
  repo?: { web_url?: string }
  pipeline?: { web_url?: string }
  pipelines_url?: string
  deployment?: { url?: string }
  target?: DeployTarget
  approval?: Decision
}

// Un déploiement en attente d'approbation (GET /api/v1/approvals)
export interface Approval {
  task: Task
  team: string
  can_approve: boolean // lead de l'équipe ou admin
  can_reject: boolean // de même, ou le demandeur (il retire sa demande)
}

export type ReleaseOrigin = 'deploy' | 'promotion' | 'rollback'

// Une version déployée d'un projet dans un environnement (historique)
export interface Release {
  id: number
  project_name: string
  environment: string
  deployment_id: string
  runtime_provider: string
  image: string
  tag: string
  port: number
  status: 'deploying' | 'running' | 'failed' | 'stopped' // running : le service a démarré
  url: string
  origin: ReleaseOrigin
  promoted_from?: string
  deployed_by: string
  approved_by?: string
  task_id?: number
  created_at: string
  updated_at: string
}

// Santé d'un environnement d'un projet (GET /projects/{nom}/health)
export interface Signals {
  up: number | null
  request_rate: number | null // req/s
  error_ratio: number | null // 0..1
  latency_p99: number | null // secondes
  availability: number | null // 0..1, sur la fenêtre des SLO
  window: string
  query: string
  requests: { time: string; value: number }[]
}

export interface SLOStatus {
  availability_target?: number
  latency_p99_target?: number
  availability_met?: boolean
  latency_met?: boolean
  error_budget_left?: number
}

export interface ServiceHealth {
  environment: string
  runtime: string
  metrics_provider: string
  logs_provider: string
  signals?: Signals
  slo?: SLOStatus
  error?: string
}

export interface LogLine { time: string; line: string }

// Secrets d'un projet (self-service) : noms et clés, jamais les valeurs
export interface SecretInfo { name: string; keys: string[]; updated_at?: string }

export interface ProjectSecrets {
  provider: string // vide : pas de section app_secrets
  prefix: string // apps/<projet>
  secrets: SecretInfo[]
}

export interface Group { name: string; path: string }

export interface IdentityGroups {
  provider?: string
  supported: boolean
  groups: Group[]
}

export interface ProjectImage {
  image: string
  port: number
  registry_provider: string
  runtime_provider: string
  tags: string[]
}

export interface CreateProjectRequest {
  name: string
  description: string
  namespace: string
  port: number
  owner: string
  tier: string
  lifecycle: string
  stack: string
  parameters: Record<string, ParamValue>
  scm_provider?: string
  runtime_provider?: string
}

export interface DeployRequest {
  project_name: string
  environment?: string
  image: string
  tag: string
  port?: number
  host_port?: number
  runtime_provider?: string
}

export interface AuditEntry {
  id: number
  action: string
  resource: string
  details: Record<string, unknown> | null
  user_id: string
  ip_address: string
  created_at: string
}

// Page Administration (GET /api/v1/admin/status)
export type ProviderKind = 'scm' | 'ci' | 'registry' | 'runtime' | 'secrets' | 'identity' | 'notifications' | 'observability'

export interface ConfigStatus {
  source: string
  revision: string
  applied_at: string
  checked_at: string
  read_error?: string
  secrets_error?: string
  refused?: { revision: string; at: string; error: string }
  warnings: string[] // configuration appliquée, mais à corriger
}

export interface ProviderStatus {
  kind: ProviderKind
  id: string
  type: string
  default: boolean
  last_call: { method: string; at: string; error?: string } | null
}

export interface AdminStatus {
  config: ConfigStatus
  providers: ProviderStatus[]
  stacks: {
    repo: string // vide : pas de repo de stacks
    branch: string
    path: string
    official: string[] // stacks officielles exposées ('*' : toutes)
    loaded_at: string
    error?: string
    loaded: string[]
    refused: { file: string; error: string }[]
    warnings: string[]
  }
  catalogue: {
    file: string
    synced_at: string
    error?: string
    errors: { project: string; error: string }[]
    missing: string[]
    legacy: string[] // fiches à l'ancien format (symphony/v1)
  }
  discovery: DiscoveryStatus
}

// Dernier scan de la découverte des services existants (catalogue.discovery)
export interface DiscoveryStatus {
  enabled: boolean
  interval: string
  scan_at: string | null
  error?: string
  sources: {
    key: string // <scm>/<groupe>
    scm: string
    group: string
    ci: string
    registry: string
    exclude?: string[]
    repos: number // repos parcourus (hors exclus)
    projects: string[]
    imported: string[] // nouveaux à ce scan
    excluded: number
    no_fiche: number
    error?: string // groupe illisible
  }[]
  errors: { source: string; repo: string; error: string }[]
  orphans: { project: string; source: string; repo: string }[]
}

// Vérification d'un provider (GET /api/v1/admin/providers/check)
export interface ProviderCheck {
  kind: ProviderKind
  id: string
  ok: boolean
  detail?: string
  error?: string
  duration_ms: number
}
