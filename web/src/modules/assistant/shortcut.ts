/**
 * Assistant keyboard shortcut: Alt+Shift+A (Option+Shift+A on macOS).
 * Matched on `KeyboardEvent.code` so it works on every keyboard layout and
 * does not collide with browser shortcuts (Ctrl/Cmd+J, Ctrl+Shift+A, ...).
 */
export function isAssistantShortcut(e: Pick<KeyboardEvent, 'code' | 'altKey' | 'shiftKey' | 'ctrlKey' | 'metaKey'>): boolean {
  return e.code === 'KeyA' && e.altKey && e.shiftKey && !e.ctrlKey && !e.metaKey
}

export function isMac(platform = typeof navigator !== 'undefined' ? navigator.platform || navigator.userAgent : ''): boolean {
  return /Mac|iPhone|iPad/i.test(platform)
}

export function shortcutLabel(mac = isMac()): string {
  return mac ? '⌥⇧A' : 'Alt+Shift+A'
}
