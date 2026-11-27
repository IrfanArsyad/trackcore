import type { ErrorRules } from '@/shared/api/errorRules'

/**
 * Identity (internal/modules/identity) error messages → `auth.errors.*`.
 * Server messages are matched case-insensitively and exactly.
 */
const m = (match: string, key: string, code?: string) => ({ match, key: `auth.errors.${key}`, code })

export default {
  messages: [
    m('setup has already been completed', 'setupDone', 'conflict'),
    m('initial setup has not been completed', 'setupPending', 'conflict'),
    m('invalid setup token', 'setupToken', 'forbidden'),
    m('a user with this email already exists', 'emailTaken', 'conflict'),
    m('two-factor authentication is already enabled', 'totpAlreadyEnabled', 'conflict'),
    m('two-factor authentication is not enabled', 'totpNotEnabled', 'conflict'),
    m('generate a secret first (POST /account/totp)', 'totpGenerateFirst', 'conflict'),
    m('two-factor authentication is mandatory on this server', 'totpMandatory', 'forbidden'),
    m('reset your own two-factor authentication on the account page', 'totpResetSelf', 'forbidden'),
    m('only server administrators may reset a server administrator', 'totpResetServerAdmin', 'forbidden'),
    m('the last administrator of a tenant cannot be deleted', 'lastAdminDelete', 'conflict'),
    m('the last administrator of a tenant cannot be demoted, disabled or expired', 'lastAdmin', 'conflict'),
    m('the last server administrator cannot be removed', 'lastServerAdmin', 'conflict'),
    m('administrator role required', 'adminRequired', 'forbidden'),
    m('server administrator required', 'serverAdminRequired', 'forbidden'),
    m('manager or administrator role required', 'managerRequired', 'forbidden'),
    m('cannot assign a role above your own', 'roleAbove', 'forbidden'),
    m('cannot modify a user with a higher role', 'higherRole', 'forbidden'),
    m('cannot delete a user with a higher role', 'higherRoleDelete', 'forbidden'),
    m('change your own password with PUT /account/password', 'ownPassword', 'forbidden'),
    m('no password is set for this account; use password reset', 'noPassword', 'forbidden'),
    m('only administrators may set quotas', 'quotaAdmin', 'forbidden'),
    m('only administrators may change quotas', 'quotaAdmin', 'forbidden'),
    m('only server administrators may change server administration', 'serverAdminChange', 'forbidden'),
    m('only server administrators may grant server administration', 'serverAdminChange', 'forbidden'),
    m('only server administrators may delete a server administrator', 'serverAdminDelete', 'forbidden'),
    m('expiration time cannot exceed your own', 'expiration', 'forbidden'),
    m('password login is disabled; use single sign-on', 'ssoOnly', 'forbidden'),
    m('read-only account', 'readonly', 'forbidden'),
    m('device modification not permitted for this account', 'deviceReadonly', 'forbidden'),
    m('registration is disabled', 'registrationDisabled', 'forbidden'),
    m('this operation requires an interactive session', 'interactive', 'forbidden'),
    m('you cannot change your own permissions', 'ownPermissions', 'forbidden'),
    m('you cannot change your own role, restrictions or expiration', 'ownRole', 'forbidden'),
    m('you cannot delegate management of yourself', 'ownDelegate', 'forbidden'),
    m('you cannot delete your own account', 'ownDelete', 'forbidden'),
    m('you cannot disable your own account', 'ownDisable', 'forbidden'),
    m('you cannot delete your own tenant', 'ownTenantDelete', 'forbidden'),
    m('you cannot suspend your own tenant', 'ownTenantSuspend', 'forbidden'),
    m('too many failed login attempts; try again later', 'lockedOut', 'rate_limited'),
    m('no default tenant configured', 'noDefaultTenant', 'unavailable'),
    m('the configured default tenant does not exist', 'noDefaultTenant', 'unavailable'),
    m('the default tenant is suspended', 'defaultTenantSuspended', 'unavailable'),
    m('single sign-on provider unavailable', 'ssoUnavailable', 'unavailable'),
  ],
  fields: [
    { match: 'invalid one-time code', key: 'auth.errors.invalidCode' },
    { match: 'incorrect password', key: 'auth.errors.incorrectPassword' },
    { match: 'invalid or expired reset token', key: 'auth.errors.resetToken' },
  ],
} satisfies ErrorRules
