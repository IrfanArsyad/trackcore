import type { Route } from '@playwright/test'
import { test, expect, MockApi, expectNoA11yViolations } from './fixtures/mockApi'

/** Optional AI assistant (ADR-015) against a mocked `/assistant/*` API. */

const INFO = {
  enabled: true,
  providers: [
    { id: 'claude', name: 'Claude', type: 'anthropic', model: 'claude-opus-5-5' },
    { id: 'local', name: 'Ollama', type: 'openai', model: 'qwen2.5' },
  ],
  defaultProvider: 'claude',
  dataNotice: 'Conversation text and tool results are sent to the selected AI provider.',
  maxToolCalls: 8,
}

const ev = (event: string, data: unknown) => `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`

const PING = ': ping\n\n' // server heartbeat comment, every 15 s

const ANSWER_STREAM =
  ev('conversation', { id: 'conv-1', title: 'Moving vehicles' }) +
  PING +
  ev('tool', { id: 't1', name: 'list_devices', status: 'started' }) +
  ev('tool', { id: 't1', name: 'list_devices', status: 'done', summary: 'Fetched 4 devices' }) +
  ev('tool', { id: 't2', name: 'get_live_status', status: 'done' }) +
  PING +
  ev('text', { delta: 'Two vehicles are **moving**:\n\n| Vehicle | Speed |\n|:--|--:|\n' }) +
  ev('text', { delta: '| Truck BSD 01 | 54 km/h |\n| Van Serpong 02 | 35 km/h |\n\n<script>window.__xss = 1</script>' }) +
  ev('done', { usage: { inputTokens: 120, outputTokens: 40 }, stopReason: 'end_turn' })

function enable(mock: MockApi, info: Record<string, unknown> = INFO) {
  mock.on('GET', '/assistant/info', () => ({ body: info }))
  mock.on('GET', '/assistant/conversations', () => ({
    body: { items: [{ id: 'conv-0', title: 'Alarms this morning', providerId: 'claude', createdAt: '2026-11-26T01:00:00Z', updatedAt: '2026-11-26T01:05:00Z' }], nextCursor: null },
  }))
}

async function openPanel(page: import('@playwright/test').Page, acknowledge = true) {
  await page.goto('/fleet')
  await page.getByTestId('assistant-open').click()
  const panel = page.getByTestId('assistant-panel')
  await expect(panel).toBeVisible()
  if (acknowledge) await panel.getByTestId('assistant-notice-accept').click()
  return panel
}

test.describe('AI assistant', () => {
  test('streams an answer with tool activity chips and renders safe Markdown', async ({ page, mock }) => {
    enable(mock)
    mock.on('POST', '/assistant/chat', () => ({ contentType: 'text/event-stream', body: ANSWER_STREAM }))
    await page.goto('/fleet')
    const trigger = page.getByTestId('assistant-open')
    await expect(trigger).toHaveAttribute('aria-keyshortcuts', 'Alt+Shift+A')
    await trigger.click()
    const panel = page.getByTestId('assistant-panel')
    await expect(panel.getByRole('heading', { name: 'AI assistant' })).toBeVisible()

    // the provider data notice must be acknowledged before chatting
    await expect(panel.getByTestId('assistant-notice')).toContainText('sent to the selected AI provider')
    await expect(panel.getByTestId('assistant-input')).toBeDisabled()
    await panel.getByTestId('assistant-notice-accept').click()
    await expect(panel.getByTestId('assistant-notice')).toBeHidden()
    await expect(panel.getByTestId('assistant-input')).toBeFocused()

    await expect(panel.getByTestId('assistant-provider')).toHaveValue('claude')
    await panel.getByTestId('assistant-provider').selectOption('local')
    await panel.getByTestId('assistant-starter').filter({ hasText: 'Which vehicles are moving right now?' }).click()

    const answer = panel.locator('[data-role="assistant"]')
    await expect(answer).toHaveAttribute('data-status', 'done')
    const tools = answer.getByTestId('assistant-tool')
    await expect(tools).toHaveCount(2)
    await expect(tools.nth(0)).toHaveText(/Fetched 4 devices/)
    await expect(tools.nth(0)).toHaveAttribute('data-status', 'done')
    await expect(tools.nth(1)).toContainText('Reading live fleet status')
    await expect(answer.getByRole('table')).toBeVisible()
    await expect(answer.getByRole('cell', { name: '54 km/h' })).toBeVisible()
    await expect(answer.locator('strong')).toHaveText('moving')
    // raw HTML from the model is shown as text, never executed
    await expect(answer).toContainText('<script>window.__xss = 1</script>')
    expect(await page.evaluate(() => (window as unknown as { __xss?: number }).__xss)).toBeUndefined()
    await expect(panel.getByTestId('assistant-conversation-title')).toHaveText('Moving vehicles')
    await expect(page.getByTestId('assistant-live')).toHaveText('The answer is complete.')

    const req = mock.last('POST', '/assistant/chat')
    expect(req?.body).toEqual({ message: 'Which vehicles are moving right now?', providerId: 'local', language: 'en' })
    expect(req?.headers['x-csrf-token']).toBe('test-csrf-token')
    await expect(answer.getByTestId('assistant-copy')).toBeVisible()
    await expectNoA11yViolations(page)
  })

  test('is hidden everywhere when the module is disabled or not deployed', async ({ page, mock }) => {
    mock.on('GET', '/assistant/info', () => ({ body: { enabled: false, providers: [] } }))
    await page.goto('/devices')
    await expect(page.getByRole('heading', { level: 1, name: 'Devices' })).toBeVisible()
    await expect(page.getByTestId('assistant-open')).toHaveCount(0)
    await page.keyboard.press('Alt+Shift+A')
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0)

    // not deployed: the info route 404s
    mock.on('GET', '/assistant/info', () => ({ status: 404, body: { error: { code: 'not_found', message: 'route not found', requestId: 'r' } } }))
    await page.reload()
    await expect(page.getByRole('heading', { level: 1, name: 'Devices' })).toBeVisible()
    await expect(page.getByTestId('assistant-open')).toHaveCount(0)
  })

  test('stops a running answer', async ({ page, mock }) => {
    enable(mock)
    let pending: Route | null = null
    await page.route('**/api/v1/assistant/chat', (route) => {
      pending = route // never answered: the user stops the turn
    })
    const panel = await openPanel(page)
    await panel.getByTestId('assistant-input').fill('Summarise yesterday')
    await panel.getByTestId('assistant-input').press('Enter')
    const stop = panel.getByTestId('assistant-stop')
    await expect(stop).toBeVisible()
    await expect(panel.getByTestId('assistant-log')).toHaveAttribute('aria-busy', 'true')
    await expect(panel.getByText('Thinking…')).toBeVisible()
    await stop.click()
    const answer = panel.locator('[data-role="assistant"]')
    await expect(answer).toHaveAttribute('data-status', 'stopped')
    await expect(answer.getByTestId('assistant-stopped')).toBeVisible()
    await expect(panel.getByTestId('assistant-send')).toBeVisible()
    await expect(answer.getByTestId('assistant-retry')).toBeVisible()
    await (pending as Route | null)?.abort().catch(() => undefined)
  })

  test('explains rate limiting and offers a retry', async ({ page, mock }) => {
    enable(mock)
    let calls = 0
    mock.on('POST', '/assistant/chat', () => {
      calls++
      if (calls === 1) return { status: 429, body: { error: { code: 'rate_limited', message: 'too many requests', requestId: 'req-rl-1' } } }
      return { contentType: 'text/event-stream', body: ev('text', { delta: 'No alarms today.' }) + ev('done', {}) }
    })
    const panel = await openPanel(page)
    await panel.getByTestId('assistant-input').fill('Any alarms today?')
    await panel.getByTestId('assistant-send').click()
    const error = panel.getByTestId('assistant-error')
    await expect(error).toContainText('You are sending messages too quickly')
    await expect(error).toContainText('req-rl-1')
    await panel.getByTestId('assistant-retry').click()
    await expect(panel.getByTestId('assistant-answer')).toHaveText('No alarms today.')
    await expect(panel.locator('[data-role="user"]')).toHaveCount(1)
  })

  test('shows the final stream error (no done event follows) and a pre-stream 503', async ({ page, mock }) => {
    enable(mock)
    let calls = 0
    mock.on('POST', '/assistant/chat', () => {
      calls++
      if (calls === 1)
        return {
          contentType: 'text/event-stream',
          body:
            ev('conversation', { id: 'conv-2', title: 'Trips' }) +
            PING +
            ev('tool', { id: 't1', name: 'get_trips', status: 'started', summary: 'Fetching trips' }) +
            ev('text', { delta: 'Looking at yesterday' }) +
            PING +
            ev('error', { code: 'provider_unavailable', message: 'The AI provider is unavailable right now.' }),
        }
      return { status: 503, body: { error: { code: 'unavailable', message: 'assistant disabled', requestId: 'req-503' } } }
    })
    const panel = await openPanel(page)
    await panel.getByTestId('assistant-input').fill('Summarise yesterday')
    await panel.getByTestId('assistant-input').press('Enter')
    const answer = panel.locator('[data-role="assistant"]').first()
    await expect(answer).toHaveAttribute('data-status', 'error')
    await expect(answer.getByTestId('assistant-error')).toContainText('The AI provider is unavailable right now.')
    await expect(answer).toContainText('Looking at yesterday')
    // the tool never finished: shown as failed, never as still running
    await expect(answer.getByTestId('assistant-tool')).toHaveAttribute('data-status', 'error')
    await expect(page.getByTestId('assistant-live')).toHaveText('The answer could not be completed.')

    await panel.getByTestId('assistant-input').fill('And today?')
    await panel.getByTestId('assistant-send').click()
    const second = panel.locator('[data-role="assistant"]').nth(1)
    await expect(second.getByTestId('assistant-error')).toContainText('temporarily unavailable')
    await expect(second.getByTestId('assistant-error')).toContainText('req-503')
  })

  test('opens with the keyboard shortcut, closes with Escape and restores focus', async ({ page, mock }) => {
    enable(mock)
    await page.goto('/devices')
    await expect(page.getByTestId('assistant-open')).toBeVisible()
    await page.keyboard.press('Alt+Shift+A')
    const panel = page.getByTestId('assistant-panel')
    await expect(panel).toBeVisible()
    await expect(page.getByTestId('assistant-open')).toHaveAttribute('aria-expanded', 'true')
    await panel.getByTestId('assistant-notice-accept').click()
    await expect(panel.getByTestId('assistant-input')).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(panel).toBeHidden()
    await expect(page.getByTestId('assistant-open')).toBeFocused()
  })

  test('lists, opens and deletes conversations', async ({ page, mock }) => {
    enable(mock)
    mock.on('GET', /^\/assistant\/conversations\/conv-0$/, () => ({
      body: {
        id: 'conv-0',
        title: 'Alarms this morning',
        providerId: 'claude',
        messages: [
          { role: 'user', text: 'Any alarms this morning?', createdAt: '2026-11-26T01:00:00Z' },
          { role: 'assistant', text: 'One **SOS** alarm on Truck BSD 01.', tools: [{ name: 'get_events', summary: 'Checked events', status: 'done' }], createdAt: '2026-11-26T01:00:05Z' },
        ],
      },
    }))
    mock.on('DELETE', /^\/assistant\/conversations\/conv-0$/, () => ({ status: 204 }))
    const panel = await openPanel(page)
    await panel.getByTestId('assistant-history').click()
    await panel.getByTestId('assistant-conversation').click()
    await expect(panel.locator('[data-role="assistant"]')).toContainText('One SOS alarm on Truck BSD 01.')
    await expect(panel.getByTestId('assistant-tool')).toHaveText(/Checked events/)
    await panel.getByTestId('assistant-history').click()
    await panel.getByRole('button', { name: 'Delete conversation “Alarms this morning”' }).click()
    await page.getByTestId('confirm-ok').click()
    await expect(panel.getByTestId('assistant-conversation')).toHaveCount(0)
    expect(mock.last('DELETE', '/assistant/conversations/conv-0')).toBeTruthy()
  })

  test('dark theme with an answer open has no accessibility violations', async ({ page, mock }) => {
    await page.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ theme: 'dark' })))
    enable(mock)
    mock.on('POST', '/assistant/chat', () => ({ contentType: 'text/event-stream', body: ANSWER_STREAM }))
    const panel = await openPanel(page)
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
    await panel.getByTestId('assistant-starter').first().click()
    await expect(panel.locator('[data-role="assistant"]')).toHaveAttribute('data-status', 'done')
    await expectNoA11yViolations(page)
  })
})

test.describe('product credit', () => {
  test('shows a localized "Powered by studiolab.id" link in the sidebar and on the login page', async ({ page, mock }) => {
    void mock
    await page.goto('/devices')
    const credit = page.getByRole('complementary').getByTestId('credit-link')
    await expect(credit).toHaveText('Powered by studiolab.id')
    await expect(credit).toHaveAttribute('href', 'https://studiolab.id')
    await expect(credit).toHaveAttribute('target', '_blank')
    await expect(credit).toHaveAttribute('rel', 'noopener')

    const anon = new MockApi({ loggedIn: false })
    await anon.install(page)
    await page.goto('/login')
    await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
    await expect(page.getByTestId('credit-link')).toHaveAttribute('href', 'https://studiolab.id')
    await page.getByLabel('Language').selectOption('id')
    await expect(page.getByTestId('credit-link')).toHaveText('Didukung oleh studiolab.id')
    await expectNoA11yViolations(page)
  })
})

test.describe('AI assistant on mobile @mobile', () => {
  test.skip(({ isMobile }) => !isMobile, 'mobile viewport only')

  test('opens from the navigation drawer as a bottom sheet', async ({ page, mock }) => {
    enable(mock, { ...INFO, dataNotice: '' })
    await page.goto('/fleet')
    await expect(page.getByTestId('bottom-sheet')).toBeVisible()
    await page.getByTestId('open-nav').click()
    await page.getByRole('dialog').getByTestId('nav-assistant').click()
    const sheet = page.getByRole('dialog', { name: 'AI assistant' })
    await expect(sheet).toBeVisible()
    await expect(sheet.getByTestId('assistant-starter').first()).toBeVisible()
    await sheet.getByTestId('assistant-close').click()
    await expect(sheet).toBeHidden()
  })
})
