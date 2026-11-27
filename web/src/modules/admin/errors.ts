import type { ErrorRules } from '@/shared/api/errorRules'

/** Admin module (internal/modules/admin) error messages → `admin.errors.*`. */
export default {
  messages: [
    { code: 'conflict', match: 'another backup or restore is in progress', key: 'admin.errors.backupBusy' },
    { code: 'conflict', match: 'job is running on another instance', key: 'admin.errors.jobBusy' },
    { code: 'conflict', match: /^module (\S+) is pinned by configuration/, key: 'admin.errors.modulePinned', params: (m) => ({ id: m?.[1] }) },
    { code: 'conflict', match: /^module (\S+) is required and cannot be disabled$/, key: 'admin.errors.moduleRequired', params: (m) => ({ id: m?.[1] }) },
    { code: 'unavailable', match: /^(backup dumper|module registry|scheduler|outbox) not configured$/, key: 'admin.errors.notConfigured' },
  ],
  fields: [
    { match: /^must be exactly "(.+)"$/, key: 'admin.errors.typeExactly', params: (m) => ({ text: m?.[1] }) },
    { match: 'invalid consumer name', key: 'admin.errors.consumer' },
  ],
} satisfies ErrorRules
