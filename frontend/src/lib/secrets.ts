// Secrets d'un projet et leur usage dans sa fiche (fonctions pures, testées
// dans secrets.test.ts)
import type { ProjectSecrets, Service } from '../types'

// La référence à citer dans la fiche pour une clé d'un secret du projet
export const secretRef = (s: Pick<ProjectSecrets, 'provider' | 'prefix'>, name: string, key: string): string =>
  `secret://${s.provider}/${s.prefix}/${name}#${key}`

export interface Usage { variable: string; environment: string }

// usages : pour chaque référence secret:// de la fiche, les variables qui la
// citent, par environnement
export function usages(svc: Service | null | undefined): Record<string, Usage[]> {
  const out: Record<string, Usage[]> = {}
  for (const e of svc?.spec.environments ?? []) {
    for (const [variable, value] of Object.entries(e.env ?? {})) {
      if (!value.startsWith('secret://')) continue
      ;(out[value] ??= []).push({ variable, environment: e.name })
    }
  }
  return out
}

// missing : les références de la fiche vers le coffre du projet qui ne
// désignent aucune clé existante (le déploiement échouerait)
export function missing(s: ProjectSecrets, svc: Service | null | undefined): { ref: string; uses: Usage[] }[] {
  if (!s.provider) return []
  const known = new Set(s.secrets.flatMap(x => x.keys.map(k => secretRef(s, x.name, k))))
  const mine = `secret://${s.provider}/${s.prefix}/`
  return Object.entries(usages(svc))
    .filter(([ref]) => ref.startsWith(mine) && !known.has(ref))
    .map(([ref, uses]) => ({ ref, uses }))
}

// usageLabel : « DB_PASSWORD (staging, production), API_KEY (staging) »
export function usageLabel(uses: Usage[]): string {
  const byVar = new Map<string, string[]>()
  for (const u of uses) byVar.set(u.variable, [...(byVar.get(u.variable) ?? []), u.environment])
  return [...byVar].map(([v, envs]) => `${v} (${envs.join(', ')})`).join(', ')
}
