import type { RouteRecordRaw } from 'vue-router'
import type { Capability } from '@/shared/session/permissions'

/** Native share tokens: 32 random bytes, base64url without padding (API tokens start with "tct_"). */
export function isShareToken(v: unknown): v is string {
  return typeof v === 'string' && /^[A-Za-z0-9_-]{43}$/.test(v)
}

declare module 'vue-router' {
  interface RouteMeta {
    /** i18n key of the page title (header + document.title). */
    titleKey?: string
    /** Route is reachable without a session. */
    public?: boolean
    /** Auth pages: redirect to the app when already signed in. */
    guestOnly?: boolean
    /** Every capability is required (TC-28-004). */
    caps?: Capability[]
    /** Shows the Live/History toggle in the header. */
    liveToggle?: boolean
    /** Page manages its own padding/scroll (map pages). */
    fullBleed?: boolean
    layout?: 'app' | 'auth' | 'public'
  }
}

const auth = (p: () => Promise<unknown>, titleKey: string, extra: Partial<RouteRecordRaw['meta']> = {}) => ({
  component: p as never,
  meta: { public: true, guestOnly: true, layout: 'auth' as const, titleKey, ...extra },
})

export const settingsChildren: RouteRecordRaw[] = [
  { path: '', name: 'settings', redirect: { name: 'settings-account' } },
  { path: 'account', name: 'settings-account', component: () => import('@/modules/account/pages/AccountPage.vue'), meta: { titleKey: 'settingsNav.account' } },
  { path: 'commands', name: 'settings-commands', component: () => import('@/modules/commands/pages/CommandsPage.vue'), meta: { titleKey: 'settingsNav.commands' } },
  { path: 'attributes', name: 'settings-attributes', component: () => import('@/modules/attributes/pages/ComputedAttributesPage.vue'), meta: { titleKey: 'settingsNav.attributes' } },
  { path: 'calendars', name: 'settings-calendars', component: () => import('@/modules/calendars/pages/CalendarsPage.vue'), meta: { titleKey: 'settingsNav.calendars' } },
  { path: 'notifications', name: 'settings-notifications', component: () => import('@/modules/notifications/pages/NotificationsPage.vue'), meta: { titleKey: 'settingsNav.notifications' } },
  { path: 'users', name: 'settings-users', component: () => import('@/modules/users/pages/UsersPage.vue'), meta: { titleKey: 'settingsNav.users', caps: ['manager'] } },
  { path: 'permissions', name: 'settings-permissions', component: () => import('@/modules/users/pages/PermissionsPage.vue'), meta: { titleKey: 'settingsNav.permissions', caps: ['manager'] } },
  { path: 'shares', name: 'settings-shares', component: () => import('@/modules/sharing/pages/SharesPage.vue'), meta: { titleKey: 'settingsNav.shares' } },
  { path: 'forwarders', name: 'settings-forwarders', component: () => import('@/modules/forwarders/pages/ForwardersPage.vue'), meta: { titleKey: 'settingsNav.forwarders', caps: ['admin'] } },
  { path: 'media', name: 'settings-media', component: () => import('@/modules/media/pages/MediaPage.vue'), meta: { titleKey: 'settingsNav.media' } },
  { path: 'map-layers', name: 'settings-map-layers', component: () => import('@/modules/poi/pages/MapLayersPage.vue'), meta: { titleKey: 'settingsNav.mapLayers', caps: ['admin'] } },
]

export const adminChildren: RouteRecordRaw[] = [
  // Resolved by the navigation guard after the session is restored (see guards.ts).
  { path: '', name: 'admin', component: () => import('@/app/pages/ForbiddenPage.vue') },
  { path: 'server', name: 'admin-server', component: () => import('@/modules/admin/pages/ServerSettingsPage.vue'), meta: { titleKey: 'adminNav.server', caps: ['serverAdmin'] } },
  { path: 'protocols', name: 'admin-protocols', component: () => import('@/modules/admin/pages/ProtocolsPage.vue'), meta: { titleKey: 'adminNav.protocols', caps: ['serverAdmin'] } },
  { path: 'connections', name: 'admin-connections', component: () => import('@/modules/admin/pages/ConnectionsPage.vue'), meta: { titleKey: 'adminNav.connections', caps: ['serverAdmin'] } },
  { path: 'packets', name: 'admin-packets', component: () => import('@/modules/admin/pages/PacketsPage.vue'), meta: { titleKey: 'adminNav.packets', caps: ['serverAdmin'] } },
  { path: 'unknown-devices', name: 'admin-unknown-devices', component: () => import('@/modules/admin/pages/UnknownDevicesPage.vue'), meta: { titleKey: 'adminNav.unknownDevices', caps: ['serverAdmin'] } },
  { path: 'modules', name: 'admin-modules', component: () => import('@/modules/admin/pages/ModulesPage.vue'), meta: { titleKey: 'adminNav.modules', caps: ['serverAdmin'] } },
  { path: 'audit', name: 'admin-audit', component: () => import('@/modules/admin/pages/AuditPage.vue'), meta: { titleKey: 'adminNav.audit', caps: ['audit'] } },
  { path: 'health', name: 'admin-health', component: () => import('@/modules/admin/pages/HealthPage.vue'), meta: { titleKey: 'adminNav.health', caps: ['serverAdmin'] } },
  { path: 'jobs', name: 'admin-jobs', component: () => import('@/modules/admin/pages/JobsPage.vue'), meta: { titleKey: 'adminNav.jobs', caps: ['serverAdmin'] } },
  { path: 'backups', name: 'admin-backups', component: () => import('@/modules/admin/pages/BackupsPage.vue'), meta: { titleKey: 'adminNav.backups', caps: ['serverAdmin'] } },
  { path: 'tenants', name: 'admin-tenants', component: () => import('@/modules/admin/pages/TenantsPage.vue'), meta: { titleKey: 'adminNav.tenants', caps: ['serverAdmin'] } },
]

export const routes: RouteRecordRaw[] = [
  { path: '/login', name: 'login', ...auth(() => import('@/modules/auth/pages/LoginPage.vue'), 'auth.signIn') },
  { path: '/setup', name: 'setup', ...auth(() => import('@/modules/auth/pages/SetupPage.vue'), 'auth.setupTitle', { guestOnly: false }) },
  { path: '/reset-password', name: 'reset-password', ...auth(() => import('@/modules/auth/pages/ResetPasswordPage.vue'), 'auth.resetTitle', { guestOnly: false }) },
  { path: '/register', name: 'register', ...auth(() => import('@/modules/auth/pages/RegisterPage.vue'), 'auth.registerTitle') },
  // Restricted sessions (security.totpEnforce) are routed here by the guard.
  { path: '/setup-2fa', name: 'totp-enroll', ...auth(() => import('@/modules/auth/pages/TotpEnrollPage.vue'), 'auth.totpSetupTitle', { guestOnly: false }) },
  {
    path: '/share/:token',
    name: 'public-share',
    component: () => import('@/modules/sharing/pages/PublicSharePage.vue'),
    meta: { public: true, layout: 'public', titleKey: 'sharing.publicTitle' },
  },
  {
    path: '/',
    component: () => import('@/app/layout/AppShell.vue'),
    meta: { layout: 'app' },
    children: [
      // "/?token=<share token>": links created by Traccar clients (POST /api/share/device)
      { path: '', redirect: (to) => (isShareToken(to.query.token) ? { name: 'public-share', params: { token: to.query.token }, query: {} } : { name: 'fleet' }) },
      { path: 'fleet', name: 'fleet', component: () => import('@/modules/tracking/pages/FleetPage.vue'), meta: { titleKey: 'nav.fleet', liveToggle: true, fullBleed: true } },
      { path: 'history', name: 'history', component: () => import('@/modules/history/pages/HistoryPage.vue'), meta: { titleKey: 'nav.history', liveToggle: true, fullBleed: true } },
      { path: 'trips', name: 'trips', component: () => import('@/modules/trips/pages/TripsPage.vue'), meta: { titleKey: 'nav.trips' } },
      { path: 'activity', name: 'activity', component: () => import('@/modules/events/pages/ActivityPage.vue'), meta: { titleKey: 'nav.activity' } },
      // e-mail and push links (notifications: <publicUrl>/event/<id>)
      { path: 'event/:id', redirect: (to) => ({ name: 'activity', query: { event: String(to.params.id) } }) },
      { path: 'devices', name: 'devices', component: () => import('@/modules/devices/pages/DevicesPage.vue'), meta: { titleKey: 'nav.devices' } },
      { path: 'groups', name: 'groups', component: () => import('@/modules/devices/pages/GroupsPage.vue'), meta: { titleKey: 'nav.groups' } },
      { path: 'drivers', name: 'drivers', component: () => import('@/modules/drivers/pages/DriversPage.vue'), meta: { titleKey: 'nav.drivers' } },
      { path: 'geofences', name: 'geofences', component: () => import('@/modules/geofences/pages/GeofencesPage.vue'), meta: { titleKey: 'nav.geofences', fullBleed: true } },
      { path: 'poi', name: 'poi', component: () => import('@/modules/poi/pages/PoiPage.vue'), meta: { titleKey: 'nav.poi', fullBleed: true } },
      { path: 'maintenance', name: 'maintenance', component: () => import('@/modules/maintenance/pages/MaintenancePage.vue'), meta: { titleKey: 'nav.maintenance' } },
      { path: 'orders', name: 'orders', component: () => import('@/modules/orders/pages/OrdersPage.vue'), meta: { titleKey: 'nav.orders' } },
      { path: 'reports', name: 'reports', component: () => import('@/modules/reports/pages/ReportsPage.vue'), meta: { titleKey: 'nav.reports' } },
      {
        path: 'settings',
        component: () => import('@/app/layout/SectionLayout.vue'),
        props: { section: 'settings' },
        meta: { titleKey: 'nav.settings' },
        children: settingsChildren,
      },
      {
        path: 'admin',
        component: () => import('@/app/layout/SectionLayout.vue'),
        props: { section: 'admin' },
        meta: { titleKey: 'nav.admin', caps: ['audit'] },
        children: adminChildren,
      },
      { path: 'guide/:slug?', name: 'guide', component: () => import('@/modules/guide/pages/GuidePage.vue'), meta: { titleKey: 'nav.guide' } },
      { path: '403', name: 'forbidden', component: () => import('@/app/pages/ForbiddenPage.vue'), meta: { titleKey: 'states.forbidden' } },
      { path: ':pathMatch(.*)*', name: 'not-found', component: () => import('@/app/pages/NotFoundPage.vue'), meta: { titleKey: 'states.notFound' } },
    ],
  },
]
