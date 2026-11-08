import { describe, expect, it } from 'vitest'
import { dotLevel, pipelineDone, pipelineLevel } from './status'

describe('niveau des pastilles', () => {
  it('range chaque famille d\'états sur la même échelle', () => {
    expect(dotLevel('running')).toBe('ok')
    expect(dotLevel('Healthy')).toBe('ok')
    expect(dotLevel('failed')).toBe('error')
    expect(dotLevel('Degraded')).toBe('error')
    expect(dotLevel('stopped')).toBe('off')
    expect(dotLevel('inconnu')).toBe('')
    expect(dotLevel(undefined)).toBe('')
  })

  it('distingue une pipeline en cours d\'un service qui tourne', () => {
    expect(pipelineLevel('running')).toBe('warn')
    expect(pipelineLevel('success')).toBe('ok')
    expect(pipelineDone('canceled')).toBe(true)
    expect(pipelineDone('running')).toBe(false)
  })
})
