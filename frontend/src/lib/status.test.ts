import { describe, expect, it } from 'vitest'
import { pipelineDone, pipelineLevel } from './status'

describe('niveau des pastilles', () => {

  it('distingue une pipeline en cours d\'un service qui tourne', () => {
    expect(pipelineLevel('running')).toBe('warn')
    expect(pipelineLevel('success')).toBe('ok')
    expect(pipelineDone('canceled')).toBe(true)
    expect(pipelineDone('running')).toBe(false)
  })
})
