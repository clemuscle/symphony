import { beforeEach, describe, expect, it, vi } from 'vitest'
import { can, canApprove, canOperate, session } from './session'
import type { User } from '../types'

const user = (role: User['role'], teams: string[]): User =>
  ({ subject: 's', name: 'n', email: '', groups: [], teams, role })

describe('droits dans l\'UI (mêmes règles que le serveur)', () => {
  beforeEach(() => { session.user = null })

  it('compare les rôles', () => {
    session.user = user('developer', [])
    expect(can('viewer')).toBe(true)
    expect(can('developer')).toBe(true)
    expect(can('admin')).toBe(false)
    session.user = null
    expect(can('viewer')).toBe(false)
  })

  it('réserve un projet aux developers de son équipe et aux admins', () => {
    session.user = user('developer', ['team-payments'])
    expect(canOperate('team-payments')).toBe(true)
    expect(canOperate('team-identity')).toBe(false)
    expect(canOperate('')).toBe(false) // projet sans équipe : admins seulement
    session.user = user('viewer', ['team-payments'])
    expect(canOperate('team-payments')).toBe(false)
    session.user = user('admin', [])
    expect(canOperate('team-identity')).toBe(true)
  })

  it('un lead approuve pour ses équipes', () => {
    session.user = user('lead', ['team-payments'])
    expect(can('developer')).toBe(true)
    expect(can('admin')).toBe(false)
    expect(canOperate('team-payments')).toBe(true)
    expect(canApprove('team-payments')).toBe(true)
    expect(canApprove('team-identity')).toBe(false)
    session.user = user('developer', ['team-payments'])
    expect(canApprove('team-payments')).toBe(false)
    session.user = user('admin', [])
    expect(canApprove('team-identity')).toBe(true)
  })
})

describe('chargement de la session', () => {
  it('dit que Symphony ne répond pas au lieu de laisser la page vide', async () => {
    const { api } = await import('../api')
    const { loadSession } = await import('./session')
    const me = vi.spyOn(api, 'me').mockRejectedValueOnce(new Error('Network Error'))
    await loadSession()
    expect(session.loaded).toBe(false)
    expect(session.error).toBe('Network Error')
    me.mockRestore()
  })
})
