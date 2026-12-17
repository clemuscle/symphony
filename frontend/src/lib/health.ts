// Santé d'un service : mesures lisibles et état face aux SLO (fonctions
// pures, testées dans health.test.ts)
import type { ServiceHealth } from '../types'

export function rate(v: number | null | undefined): string {
  if (v == null) return '—'
  return v >= 10 ? `${Math.round(v)} req/s` : `${v.toFixed(v >= 1 ? 1 : 2)} req/s`
}

export function percent(v: number | null | undefined, digits = 2): string {
  if (v == null) return '—'
  const fixed = (v * 100).toFixed(digits)
  // Zéros inutiles après la virgule seulement (100 reste 100)
  return `${fixed.includes('.') ? fixed.replace(/\.?0+$/, '') : fixed} %`
}

export function latency(v: number | null | undefined): string {
  if (v == null) return '—'
  return v < 1 ? `${Math.round(v * 1000)} ms` : `${v.toFixed(2)} s`
}

export type Level = 'ok' | 'warn' | 'error' | 'unknown'

// level : l'état d'un environnement (pastille) : instances qui ne répondent
// pas ou SLO manqué → error ; budget d'erreur presque épuisé ou erreurs → warn
export function level(h: ServiceHealth): Level {
  const s = h.signals
  if (h.error) return 'error'
  if (!s) return 'unknown'
  if (s.up != null && s.up < 1) return 'error'
  if (h.slo?.availability_met === false || h.slo?.latency_met === false) return 'error'
  if ((h.slo?.error_budget_left ?? 1) < 0.25 || (s.error_ratio ?? 0) > 0.01) return 'warn'
  if (s.up == null && s.request_rate == null) return 'unknown'
  return 'ok'
}

// sparkline : les points d'une série, en chemin SVG (largeur w, hauteur h)
export function sparkline(values: number[], w = 120, h = 24): string {
  if (values.length < 2) return ''
  const max = Math.max(...values, 1e-9)
  const step = w / (values.length - 1)
  return values.map((v, i) => `${i ? 'L' : 'M'}${(i * step).toFixed(1)},${(h - (v / max) * h).toFixed(1)}`).join(' ')
}
