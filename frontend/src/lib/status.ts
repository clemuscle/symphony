// Niveau d'une pastille (.dot dans style.css) : la même échelle pour un
// déploiement, une version de l'historique, un objet Kubernetes, un provider
// ou la santé d'un service
export type DotLevel = 'ok' | 'warn' | 'error' | 'off' | ''

const levels: Record<string, DotLevel> = {
  // Déploiement (statuts communs aux runtimes) et version de l'historique
  running: 'ok', deploying: 'warn', error: 'error', failed: 'error', stopped: 'off',
  // Santé Argo CD d'un objet
  Healthy: 'ok', Progressing: 'warn', Suspended: 'warn', Degraded: 'error', Missing: 'error',
  // Provider, santé d'un service (lib/admin.ts, lib/health.ts)
  ok: 'ok', warn: 'warn', unknown: '',
}

// dotLevel : le niveau de la pastille d'un état ; inconnu : neutre
export const dotLevel = (status: string | undefined): DotLevel => levels[status ?? ''] ?? ''

// Une pipeline finie (statuts de Symphony : ceux de GitLab CI, GitHub traduit)
const pipelineEnd: Record<string, DotLevel> = { success: 'ok', failed: 'error', canceled: 'off', skipped: 'off' }
export const pipelineDone = (status: string): boolean => status in pipelineEnd

// pipelineLevel : le niveau d'une pipeline ; en cours ou en attente : warn
export const pipelineLevel = (status: string): DotLevel => pipelineEnd[status] ?? 'warn'
