import type { ErrorRules } from '@/shared/api/errorRules'

/**
 * Devices module (internal/modules/devices) error messages → `devices.errors.*`.
 * Also used for the per-row diagnostics of the CSV import report
 * (`importRowMessage`, rows carry `code` + `fields`).
 */
export default {
  messages: [
    { code: 'conflict', match: 'a device with this identifier is already registered', key: 'devices.errors.duplicate' },
    { code: 'bad_request', match: 'malformed CSV row', key: 'devices.errors.malformedRow' },
  ],
  fields: [
    { match: 'must not contain whitespace', key: 'devices.errors.noWhitespace' },
    { match: 'unknown category', key: 'devices.errors.unknownCategory' },
    { match: 'group not found', key: 'devices.errors.groupNotFound' },
    { match: 'group not found (use the group id or exact name)', key: 'devices.errors.groupNotFoundByName' },
    { match: 'several groups have this name, use the group id', key: 'devices.errors.groupAmbiguous' },
    { match: 'groups unavailable', key: 'devices.errors.groupsUnavailable' },
    { match: 'must be true or false', key: 'devices.errors.trueFalse' },
    { match: 'must be ISO-8601', key: 'devices.errors.isoTime' },
    { match: 'must be a JSON object', key: 'devices.errors.jsonObject' },
  ],
} satisfies ErrorRules
