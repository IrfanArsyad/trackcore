import { describe, expect, it } from 'vitest'
import messages from './locales'
import { JOB_NAMES, MODULE_IDS, SERVER_SETTING_GROUPS, SERVER_SETTING_KEYS } from './settingFieldKeys'
import { auditActorLabel, isDestructiveJob, jobNameKey } from './helpers'

type Tree = Record<string, unknown>
const get = (tree: unknown, path: string): unknown => path.split('.').reduce<unknown>((n, k) => (n && typeof n === 'object' ? (n as Tree)[k] : undefined), tree)

describe('admin localisation coverage', () => {
  for (const lang of ['en', 'id'] as const) {
    const m = messages[lang]
    it(`${lang}: every server setting has its own label and hint`, () => {
      const labels = new Set<string>()
      for (const key of SERVER_SETTING_KEYS) {
        const base = `settingFields.${key.replace(/[.-]/g, '_')}`
        const label = get(m, `${base}.label`)
        expect(typeof label, key).toBe('string')
        expect(typeof get(m, `${base}.hint`), key).toBe('string')
        labels.add(label as string)
      }
      // no two settings share a label (the old "Url"/"Token"/"Mode" problem)
      expect(labels.size).toBe(SERVER_SETTING_KEYS.length)
    })
    it(`${lang}: groups, modules, readiness checks and jobs are named`, () => {
      for (const g of SERVER_SETTING_GROUPS) expect(typeof get(m, `settings.groups.${g}`), g).toBe('string')
      for (const id of MODULE_IDS) {
        expect(typeof get(m, `moduleInfo.${id}.name`), id).toBe('string')
        expect(typeof get(m, `moduleInfo.${id}.description`), id).toBe('string')
      }
      for (const c of ['database', 'migrations', 'listeners', 'startup']) expect(typeof get(m, `readinessChecks.${c}`), c).toBe('string')
      for (const j of JOB_NAMES) expect(typeof get(m, jobNameKey(j).replace(/^admin\./, '')), j).toBe('string')
    })
  }
})

describe('job and audit helpers', () => {
  it('flags jobs that delete data', () => {
    for (const j of ['reports.retention', 'sharing.purge', 'admin.backup', 'positions.partitions', 'platform.outbox-purge']) {
      expect(isDestructiveJob(j), j).toBe(true)
    }
    for (const j of ['reports.jobs', 'forwarding.positions', 'location.geocoder', 'identity.cleanup']) expect(isDestructiveJob(j), j).toBe(false)
  })
  it('labels share-link and system actors', () => {
    const t = (k: string, p?: Record<string, unknown>) => `${k}${p ? JSON.stringify(p) : ''}`
    expect(auditActorLabel({ actorType: 'share', actorId: '0123456789ab', actorName: 'Truk 1', actorOwnerEmail: 'o@x.y' }, t)).toBe(
      'admin.audit.actorShare{"name":"Truk 1"} (admin.audit.actorShareBy{"email":"o@x.y"})',
    )
    expect(auditActorLabel({ actorType: 'share', actorId: '0123456789ab' }, t)).toBe('admin.audit.actorShareUnnamed{"id":"01234567"}')
    expect(auditActorLabel({ actorType: 'system' }, t)).toBe('admin.audit.actorSystem')
    expect(auditActorLabel({ actorType: 'user', actorId: 'u1', actorEmail: 'a@b.c' }, t, () => 'Budi')).toBe('Budi')
    expect(auditActorLabel({ actorType: 'user', actorId: 'u1', actorEmail: 'a@b.c' }, t)).toBe('a@b.c')
  })
})
