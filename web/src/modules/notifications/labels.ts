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

/** Event type column of the delivery ledger (`test` = a test send). */
export function deliveryTypeLabel(type?: string | null): string {
  if (!type) return '–'
  if (type === 'test') return t('notifications.testDeliveryType')
  return eventTypeLabel(type)
}

/**
 * Recipient column of the delivery ledger. User-addressed channels whose
 * address is the user id (web) show the user's name and e-mail instead
 * (resolved by the server, tenant-scoped); other channels show the address.
 */
export function deliveryRecipient(d: { channel?: string; recipient?: string; userId?: string | null; userName?: string; userEmail?: string }): string {
  const byId = d.channel === 'web' || (!!d.userId && d.recipient === d.userId)
  if (byId) {
    const who = [d.userName, d.userEmail].filter(Boolean).join(' · ')
    if (who) return who
  }
  return d.recipient || '–'
}
