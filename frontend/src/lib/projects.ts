// Fonctions pures autour des projets et de leur fiche (testées dans
// projects.test.ts)
import type { Deployment, Project } from '../types'

export const tier = (p: Project): string => p.service?.metadata.tier || 'standard'
export const lifecycle = (p: Project): string => p.service?.metadata.lifecycle || ''

// Cycle de vie (maturité déclarée dans la fiche), en mots qui ne se confondent
// pas avec les environnements où le projet est déployé
export const lifecycleLabels: Record<string, string> = {
  experimental: 'expérimental', staging: 'en rodage', production: 'en service', deprecated: 'obsolète',
}
export const lifecycleLabel = (value: string): string => lifecycleLabels[value] || value
export const owner = (p: Project): string => p.service?.metadata.owner || p.team || ''

// Règles du serveur (provider.CheckName, provider.DefaultPort)
export const DEFAULT_PORT = 8080
export const validName = (name: string): boolean => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(name)

export const shortURL = (u: string): string => u.replace(/^https?:\/\//, '')

export const deploymentsOf = (p: Project, all: Deployment[]): Deployment[] =>
  all.filter(d => (d.project || d.name) === p.name)

export interface ProjectFilter { search: string; tier: string; lifecycle: string }

// Recherche dans le nom, la description, l'équipe, le langage et les tags
export function filterProjects(projects: Project[], f: ProjectFilter): Project[] {
  const q = f.search.trim().toLowerCase()
  return projects.filter(p => {
    const haystack = [p.name, p.description, owner(p), p.language, ...(p.service?.metadata.tags ?? [])]
    return (!q || haystack.some(v => v?.toLowerCase().includes(q)))
      && (!f.tier || tier(p) === f.tier)
      && (!f.lifecycle || lifecycle(p) === f.lifecycle)
  })
}

