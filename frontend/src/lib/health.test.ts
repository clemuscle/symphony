import { describe, expect, it } from 'vitest'
import type { ServiceHealth } from '../types'
import { latency, level, percent, rate, sparkline } from './health'

const base = (signals: Partial<ServiceHealth['signals']> = {}, slo: ServiceHealth['slo'] = undefined): ServiceHealth => ({
  environment: 'production', runtime: 'argocd', metrics_provider: 'prom', logs_provider: 'loki', slo,
  signals: { up: 1, request_rate: 3, error_ratio: 0, latency_p99: 0.05, availability: 1, window: '30d', query: '', requests: [], ...signals },
})

describe('santé', () => {
  it('formate les mesures', () => {
    expect(rate(0.123)).toBe('0.12 req/s')
    expect(rate(42.4)).toBe('42 req/s')
    expect(percent(0.0012)).toBe('0.12 %')
    expect(percent(1)).toBe('100 %')
    expect(percent(1, 0)).toBe('100 %')
    expect(percent(0.5, 0)).toBe('50 %')
    expect(percent(0.9999, 3)).toBe('99.99 %')
    expect(latency(0.2)).toBe('200 ms')
    expect(latency(1.234)).toBe('1.23 s')
    expect(rate(null)).toBe('—')
  })
  it('donne un état', () => {
    expect(level(base())).toBe('ok')
    expect(level(base({ up: 0.5 }))).toBe('error')
    expect(level(base({}, { latency_met: false }))).toBe('error')
    expect(level(base({ error_ratio: 0.05 }))).toBe('warn')
    expect(level(base({}, { error_budget_left: 0.1, availability_met: true }))).toBe('warn')
    expect(level({ ...base(), error: 'indisponible' })).toBe('error')
    expect(level({ ...base(), signals: undefined })).toBe('unknown')
  })
  it('trace une série', () => {
    expect(sparkline([0, 2, 1], 10, 10)).toBe('M0.0,10.0 L5.0,0.0 L10.0,5.0')
    expect(sparkline([1])).toBe('')
  })
})
