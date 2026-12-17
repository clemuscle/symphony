import { describe, expect, it } from 'vitest'
import type { ProjectSecrets, Service } from '../types'
import { missing, secretRef, usageLabel, usages } from './secrets'

const svc = {
  spec: {
    environments: [
      { name: 'staging', env: { LOG: 'debug', DB_PASSWORD: 'secret://vault/apps/api/db#password' } },
      { name: 'production', env: { DB_PASSWORD: 'secret://vault/apps/api/db#password', STRIPE: 'secret://vault/apps/api/stripe#key' } },
    ],
  },
} as unknown as Service
const secrets: ProjectSecrets = { provider: 'vault', prefix: 'apps/api', secrets: [{ name: 'db', keys: ['password'] }] }

describe('secrets', () => {
  it('donne la référence à citer dans la fiche', () => {
    expect(secretRef(secrets, 'db', 'password')).toBe('secret://vault/apps/api/db#password')
  })
  it('retrouve les variables qui citent un secret', () => {
    expect(usages(svc)['secret://vault/apps/api/db#password']).toEqual([
      { variable: 'DB_PASSWORD', environment: 'staging' }, { variable: 'DB_PASSWORD', environment: 'production' },
    ])
    expect(usages(null)).toEqual({})
  })
  it('regroupe les usages par variable', () => {
    expect(usageLabel(usages(svc)['secret://vault/apps/api/db#password'])).toBe('DB_PASSWORD (staging, production)')
  })
  it('signale les références vers des clés absentes du coffre', () => {
    expect(missing(secrets, svc)).toEqual([
      { ref: 'secret://vault/apps/api/stripe#key', uses: [{ variable: 'STRIPE', environment: 'production' }] },
    ])
    expect(missing({ ...secrets, provider: '' }, svc)).toEqual([])
  })
})
