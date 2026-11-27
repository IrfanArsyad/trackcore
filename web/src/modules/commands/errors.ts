import type { ErrorRules } from '@/shared/api/errorRules'

/**
 * Command errors (internal/modules/commands). `409 unsafe_state` carries
 * structured `details.reasonCodes`, which the send dialog and the approve
 * toast localise themselves (sendCommand.ts); everywhere else the generic
 * title is shown instead of the English server message.
 */
export default {
  codes: [{ code: 'unsafe_state', key: 'commands.unsafeTitle' }],
} satisfies ErrorRules
