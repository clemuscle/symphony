import { reactive } from 'vue'
import { api } from '../api'
import { runtimeKind, runtimeLabel } from '../lib/icons'
import type { ProviderInfo } from '../types'

// Providers en place, par section : l'interface y lit le type d'un runtime
// qu'elle ne connaît que par son id
export const providers = reactive<{ byKind: Record<string, ProviderInfo[]> }>({ byKind: {} })

export async function loadProviders() {
  try {
    const { data } = await api.getProviders()
    providers.byKind = data ?? {}
  } catch { /* liste vide : les runtimes s'affichent par leur id */ }
}

const runtimeType = (id: string | undefined): string =>
  providers.byKind.runtime?.find(p => p.id === id)?.type ?? ''

// runtimeKindOf, runtimeLabelOf : la technologie du runtime id
export const runtimeKindOf = (id: string | undefined) => runtimeKind(runtimeType(id))
export const runtimeLabelOf = (id: string | undefined): string => runtimeLabel(runtimeType(id)) || id || ''
