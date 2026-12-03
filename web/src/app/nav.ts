import type { Component } from 'vue'
import {
  Activity,
  BookOpen,
  ClipboardList,
  FileText,
  FolderTree,
  Hexagon,
  History,
  IdCard,
  LayoutGrid,
  MapPin,
  Route,
  Settings,
  ShieldCheck,
  Truck,
  Wrench,
} from '@lucide/vue'
import type { Principal } from '@/shared/api/types'
import { can, canAll, type Capability } from '@/shared/session/permissions'

export interface NavItem {
  to: string
  name: string
  labelKey: string
  icon: Component
  caps?: Capability[]
  /** Visible when any of these capabilities is present. */
  anyCaps?: Capability[]
}

export interface NavGroup {
  labelKey?: string
  items: NavItem[]
}

/** Sidebar navigation (Fleetly-style grouped nav). */
export const NAV: NavGroup[] = [
  {
    items: [
      { to: '/fleet', name: 'fleet', labelKey: 'nav.fleet', icon: LayoutGrid },
      { to: '/trips', name: 'trips', labelKey: 'nav.trips', icon: Route },
      { to: '/history', name: 'history', labelKey: 'nav.history', icon: History },
      { to: '/activity', name: 'activity', labelKey: 'nav.activity', icon: Activity },
    ],
  },
  {
    labelKey: 'nav.groupFleet',
    items: [
      { to: '/devices', name: 'devices', labelKey: 'nav.devices', icon: Truck },
      { to: '/groups', name: 'groups', labelKey: 'nav.groups', icon: FolderTree },
      { to: '/drivers', name: 'drivers', labelKey: 'nav.drivers', icon: IdCard },
    ],
  },
  {
    labelKey: 'nav.groupPlaces',
    items: [
      { to: '/geofences', name: 'geofences', labelKey: 'nav.geofences', icon: Hexagon },
      { to: '/poi', name: 'poi', labelKey: 'nav.poi', icon: MapPin },
    ],
  },
  {
    labelKey: 'nav.groupOperations',
    items: [
      { to: '/maintenance', name: 'maintenance', labelKey: 'nav.maintenance', icon: Wrench },
      { to: '/orders', name: 'orders', labelKey: 'nav.orders', icon: ClipboardList },
      { to: '/reports', name: 'reports', labelKey: 'nav.reports', icon: FileText },
    ],
  },
  {
    labelKey: 'nav.groupSystem',
    items: [
      { to: '/settings', name: 'settings', labelKey: 'nav.settings', icon: Settings },
      { to: '/admin', name: 'admin', labelKey: 'nav.admin', icon: ShieldCheck, anyCaps: ['serverAdmin', 'audit'] },
      { to: '/guide', name: 'guide', labelKey: 'nav.guide', icon: BookOpen },
    ],
  },
]

export function itemVisible(item: { caps?: Capability[]; anyCaps?: Capability[] }, p: Principal | null): boolean {
  if (!canAll(p, item.caps)) return false
  if (item.anyCaps?.length && !item.anyCaps.some((c) => can(p, c))) return false
  return true
}

export function visibleNav(p: Principal | null, groups: NavGroup[] = NAV): NavGroup[] {
  return groups.map((g) => ({ ...g, items: g.items.filter((i) => itemVisible(i, p)) })).filter((g) => g.items.length)
}

export interface QuickCreate {
  to: string
  labelKey: string
  caps: Capability[]
}

/** "+ Add" pill targets; pages open their create dialog on `?create=1`. */
export const QUICK_CREATE: QuickCreate[] = [
  { to: '/devices?create=1', labelKey: 'nav.addDevice', caps: ['writeDevices'] },
  { to: '/groups?create=1', labelKey: 'nav.addGroup', caps: ['writeDevices'] },
  { to: '/geofences?create=1', labelKey: 'nav.addGeofence', caps: ['write'] },
  { to: '/poi?create=1', labelKey: 'nav.addPoi', caps: ['write'] },
  { to: '/drivers?create=1', labelKey: 'nav.addDriver', caps: ['write'] },
  { to: '/orders?create=1', labelKey: 'nav.addOrder', caps: ['write'] },
  { to: '/settings/notifications?create=1', labelKey: 'nav.addNotification', caps: ['write'] },
  { to: '/settings/users?create=1', labelKey: 'nav.addUser', caps: ['manager', 'write'] },
]

export interface SectionLink {
  name: string
  labelKey: string
  caps?: Capability[]
}

export const SETTINGS_NAV: SectionLink[] = [
  { name: 'settings-account', labelKey: 'settingsNav.account' },
  { name: 'settings-commands', labelKey: 'settingsNav.commands' },
  { name: 'settings-attributes', labelKey: 'settingsNav.attributes' },
  { name: 'settings-calendars', labelKey: 'settingsNav.calendars' },
  { name: 'settings-notifications', labelKey: 'settingsNav.notifications' },
  { name: 'settings-users', labelKey: 'settingsNav.users', caps: ['manager'] },
  { name: 'settings-permissions', labelKey: 'settingsNav.permissions', caps: ['manager'] },
  { name: 'settings-shares', labelKey: 'settingsNav.shares' },
  { name: 'settings-forwarders', labelKey: 'settingsNav.forwarders', caps: ['admin'] },
  { name: 'settings-media', labelKey: 'settingsNav.media' },
  { name: 'settings-map-layers', labelKey: 'settingsNav.mapLayers', caps: ['admin'] },
]

export const ADMIN_NAV: SectionLink[] = [
  { name: 'admin-server', labelKey: 'adminNav.server', caps: ['serverAdmin'] },
  { name: 'admin-protocols', labelKey: 'adminNav.protocols', caps: ['serverAdmin'] },
  { name: 'admin-connections', labelKey: 'adminNav.connections', caps: ['serverAdmin'] },
  { name: 'admin-packets', labelKey: 'adminNav.packets', caps: ['serverAdmin'] },
  { name: 'admin-unknown-devices', labelKey: 'adminNav.unknownDevices', caps: ['serverAdmin'] },
  { name: 'admin-modules', labelKey: 'adminNav.modules', caps: ['serverAdmin'] },
  { name: 'admin-audit', labelKey: 'adminNav.audit', caps: ['audit'] },
  { name: 'admin-health', labelKey: 'adminNav.health', caps: ['serverAdmin'] },
  { name: 'admin-jobs', labelKey: 'adminNav.jobs', caps: ['serverAdmin'] },
  { name: 'admin-backups', labelKey: 'adminNav.backups', caps: ['serverAdmin'] },
  { name: 'admin-tenants', labelKey: 'adminNav.tenants', caps: ['serverAdmin'] },
]
