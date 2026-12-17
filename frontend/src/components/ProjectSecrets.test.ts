import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import ProjectSecrets from './ProjectSecrets.vue'
import { api } from '../api'
import type { ProjectSecrets as Secrets, Service } from '../types'

const svc = {
  spec: { environments: [{ name: 'staging', env: { DB_PASSWORD: 'secret://vault/apps/api/db#password', KEY: 'secret://vault/apps/api/stripe#key' } }] },
} as unknown as Service
const list: Secrets = { provider: 'vault', prefix: 'apps/api', secrets: [{ name: 'db', keys: ['password'] }] }

describe('secrets du projet', () => {
  it('liste les clés, leurs usages et les références absentes, puis écrit sans garder la valeur', async () => {
    vi.spyOn(api, 'listSecrets').mockResolvedValue({ data: list } as never)
    const put = vi.spyOn(api, 'putSecret').mockResolvedValue({ data: { reference: 'secret://vault/apps/api/stripe#key' } } as never)
    const w = mount(ProjectSecrets, { props: { project: 'api', service: svc } })
    await flushPromises()
    expect(w.text()).toContain('#password')
    expect(w.text()).toContain('DB_PASSWORD (staging)')
    expect(w.find('.missing').text()).toContain('secret://vault/apps/api/stripe#key')

    const inputs = w.findAll('.secret-form input')
    await inputs[0].setValue('stripe')
    await inputs[1].setValue('key')
    await inputs[2].setValue('sk_123')
    await w.find('.secret-form').trigger('submit')
    await flushPromises()
    expect(put).toHaveBeenCalledWith('api', 'stripe', 'key', 'sk_123')
    expect((w.findAll('.secret-form input')[2].element as HTMLInputElement).value).toBe('')
    expect(w.html()).not.toContain('sk_123')
  })

  it("ne s'affiche pas sans self-service", async () => {
    vi.spyOn(api, 'listSecrets').mockResolvedValue({ data: { provider: '', prefix: '', secrets: [] } } as never)
    const w = mount(ProjectSecrets, { props: { project: 'api', service: null } })
    await flushPromises()
    expect(w.find('section').exists()).toBe(false)
  })
})
