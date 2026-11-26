import { t, te } from '@/shared/i18n'

export function eventTypeLabel(type: string): string {
  return te(`eventTypes.${type}`) ? t(`eventTypes.${type}`) : type
}

export function channelLabel(c: string): string {
  return te(`notifications.channels.${c}`) ? t(`notifications.channels.${c}`) : c
}

export function alarmLabel(a: string): string {
  return te(`alarms.${a}`) ? t(`alarms.${a}`) : a
}
