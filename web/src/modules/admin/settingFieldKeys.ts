/**
 * Server setting keys of `GET /admin/settings/schema` (internal/modules/admin
 * DefaultSchema + notifierSchema). settingsLabels.spec.ts checks every key has a
 * localised label and hint (`admin.settingFields.<key with dots → _>`).
 */
export const SERVER_SETTING_KEYS = [
  'server.name',
  'server.announcement',
  'server.readonly',
  'server.deviceReadonly',
  'server.limitCommands',
  'server.disableReports',
  'registration',
  'registration.defaultRole',
  'registration.tenantId',
  'limits.deviceLimit',
  'limits.userLimit',
  'device.defaultAttributes',
  'map.defaultLatitude',
  'map.defaultLongitude',
  'map.defaultZoom',
  'map.styleUrl',
  'map.tileUrl',
  'map.attribution',
  'map.layers',
  'map.clustering',
  'map.overlayUrl',
  'map.poiLayer',
  'geocoder.enabled',
  'geocoder.provider',
  'geocoder.url',
  'geocoder.language',
  'geocoder.onRequest',
  'ui.language',
  'ui.timezone',
  'ui.speedUnit',
  'ui.distanceUnit',
  'ui.volumeUnit',
  'ui.coordinateFormat',
  'ui.theme',
  'ui.dateFormat',
  'ui.hour12',
  'ui.forceSettings',
  'notificator.types',
  'notificator.pushover.token',
  'notificator.pushover.user',
  'notificator.pushover.url',
  'notificator.firebase.serviceAccount',
  'notificator.firebase.mode',
  'notificator.firebase.url',
  'notificator.traccar.key',
  'notificator.traccar.url',
  'notificator.whatsapp.token',
  'notificator.whatsapp.phoneNumberId',
  'notificator.whatsapp.templateName',
  'notificator.whatsapp.templateLanguage',
  'notificator.whatsapp.url',
  'notificator.telegram.proxy.url',
  'sms.aws.access',
  'sms.aws.secret',
  'sms.aws.region',
  'sms.aws.endpoint',
] as const

export const SERVER_SETTING_GROUPS = ['server', 'registration', 'limits', 'devices', 'map', 'geocoder', 'ui', 'notifications'] as const

export const MODULE_IDS = ['platform', 'foundation', 'identity', 'admin', 'operations', 'ui', 'gateway', 'protocolsdk', 'devices', 'positions', 'tracking', 'history', 'trips', 'geofences', 'telemetry', 'attributes', 'events', 'calendars', 'notifications', 'commands', 'drivers', 'maintenance', 'orders', 'poi', 'reports', 'location', 'forwarding', 'sharing', 'media', 'compatibility', 'simulator', 'quality', 'assistant'] as const

export const JOB_NAMES = ['admin.backup', 'admin.stats-retention', 'assistant.retention', 'forwarding.deliveries.purge', 'forwarding.events', 'forwarding.positions', 'gateway.capture-retention', 'identity.cleanup', 'location.geocodeCachePurge', 'location.geocoder', 'media.retention', 'platform.outbox-purge', 'positions.partitions', 'reports.jobs', 'reports.retention', 'reports.schedules', 'sharing.purge'] as const
