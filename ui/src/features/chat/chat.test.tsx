import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { AgentStatus, ChatStatus } from '../../api'
import { location, mockApi, renderApp, type Reply } from '../../test/api'
import { allReady, me, stepsAt, templates, ws } from '../../test/fixtures'
import { greeting } from './ChatHome'
import { ownAddress } from './ChatSession'
import { titleOf } from './shell'

const CONV = '11111111-2222-4333-8444-555555555555'
const ID = /^\/chat\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/

const agent: AgentStatus = { mode: 'platform', template: 'pi', templateName: 'pi', available: true }
const chatApp = (phase: string) =>
  ws('pi-chat', 'pi chat', phase, phase === 'Running' ? allReady() : stepsAt(1, 'Starting'), { template: 'chat', kind: 'chat', url: '/u/alice/pi-chat/' })

/** Server-sent events of a reply, as the gateway passes them on. */
function sse(...chunks: object[]): Reply {
  const body = chunks.map((c) => `data: ${JSON.stringify(c)}\n\n`).join('') + 'data: [DONE]\n\n'
  return { body, headers: { 'Content-Type': 'text/event-stream', 'X-Vercel-Ai-Ui-Message-Stream': 'v1' } }
}

const reply = (text: string) =>
  sse(
    { type: 'start', messageId: 'm1' },
    { type: 'start-step' },
    { type: 'text-start', id: 't1' },
    { type: 'text-delta', id: 't1', delta: text },
    { type: 'text-end', id: 't1' },
    { type: 'finish-step' },
    { type: 'finish', finishReason: 'stop' },
  )

function api(status: ChatStatus, more: Record<string, Reply | Reply[] | ((c: { path: string; body: unknown }) => Reply)> = {}, who: AgentStatus = agent) {
  return mockApi({
    'GET /api/me': { body: me },
    'GET /api/chat/status': { body: status },
    'GET /api/ai/agent': { body: who },
    'GET /api/workspaces': { body: { items: [] } },
    'GET /api/templates': { body: { items: templates } },
    'GET /api/storage': { body: { notices: [] } },
    'GET /api/shared': { body: { items: [] } },
    ...more,
  })
}

/** The conversation's messages, apart from the header that repeats the first one as its title. */
async function log() {
  return within(await screen.findByRole('log', { name: 'Conversation' }))
}

async function composer() {
  return (await screen.findByRole('textbox', { name: 'Message pi' })) as HTMLTextAreaElement
}

describe('Home is the chat', () => {
  it('greets the person with the composer in the middle, and starts no app', async () => {
    const calls = api({ enabled: true, template: 'chat' })
    renderApp('/')
    expect(await screen.findByRole('heading', { level: 1, name: new RegExp(`^${greeting()}`) })).toBeTruthy()
    await composer()
    expect(screen.getByRole('button', { name: 'Build with Pi' })).toBeTruthy()
    expect(screen.getByRole('link', { name: 'New chat' })).toBeTruthy()
    expect(calls.calls.filter((c) => c.method !== 'GET')).toEqual([])
  })

  it('goes to the Apps page when chat is off or not the person’s', async () => {
    api({ enabled: false })
    renderApp('/')
    await waitFor(() => expect(location()).toBe('/apps'))
    expect(await screen.findByRole('heading', { level: 1, name: 'Apps' })).toBeTruthy()
  })

  it('tells a person with no model to add one in Settings, with no composer', async () => {
    api({ enabled: true, template: 'chat' }, {}, { ...agent, mode: 'login' })
    renderApp('/')
    const note = await screen.findByText('Pi needs a model before it can chat.')
    expect(within(note.closest('.banner') as HTMLElement).getByRole('link', { name: 'Settings' }).getAttribute('href')).toBe('/settings/secrets')
    expect(screen.queryByRole('textbox', { name: 'Message pi' })).toBeNull()
  })

  it('creates the chat app on the first message, shows it starting, then streams the reply', async () => {
    let sent: unknown
    const calls = api(
      { enabled: true, template: 'chat' },
      {
        'POST /api/workspaces': { status: 201, body: chatApp('Starting') },
        'GET /api/workspaces/pi-chat': { body: chatApp('Running') },
        'GET /api/workspaces/pi-chat/events': { body: { items: [] } },
        [`POST /api/chat/conversations/${CONV}/messages`]: reply('unused'),
      },
    )
    // The browser picks the id; answer whatever it is.
    const fetchMock = globalThis.fetch as unknown as (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const req = input instanceof Request ? input : new Request(new URL(String(input), window.location.origin), init)
      if (req.method === 'POST' && /\/api\/chat\/conversations\/[^/]+\/messages$/.test(new URL(req.url).pathname)) {
        sent = await req.json()
        const r = reply('Here is the **plan**.')
        return new Response(r.body as string, { headers: r.headers })
      }
      return fetchMock(req)
    }) as typeof fetch

    renderApp('/')
    const box = await composer()
    await userEvent.type(box, 'Chart sales.csv by month{Enter}')
    await waitFor(() => expect(location()).toMatch(ID))
    expect(await (await log()).findByText('Chart sales.csv by month')).toBeTruthy()
    expect(calls.calls.find((c) => c.method === 'POST' && c.path === '/api/workspaces')?.body).toMatchObject({ displayName: 'pi chat', template: 'chat' })
    expect(await screen.findByText('plan')).toBeTruthy()
    expect(sent).toEqual({ text: 'Chart sales.csv by month' })
    // The finished reply is announced once, and the header shows the title.
    await waitFor(() => expect(screen.getByText(/^pi replied: Here is the/)).toBeTruthy())
    expect(screen.getByText('Chart sales.csv by month', { selector: '.chat-title' })).toBeTruthy()
    // Build with Pi is only beside the empty composer.
    expect(screen.queryByRole('button', { name: 'Build with Pi' })).toBeNull()
  })

  it('starts a stopped chat app before the first message', async () => {
    const calls = api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Stopped' } },
      {
        'POST /api/workspaces/pi-chat/start': { body: chatApp('Starting') },
        'GET /api/workspaces/pi-chat': [{ body: chatApp('Starting') }, { body: chatApp('Running') }],
        'GET /api/workspaces/pi-chat/events': { body: { items: [] } },
      },
    )
    renderApp('/')
    await userEvent.type(await composer(), 'Hello{Enter}')
    expect(await screen.findByText(/Starting your chat app/)).toBeTruthy()
    expect(await screen.findByRole('list', { name: 'Startup steps' })).toBeTruthy()
    expect(calls.count('POST', '/api/workspaces/pi-chat/start')).toBe(1)
    expect(calls.count('POST', '/api/workspaces')).toBe(0)
  })

  it('stops a streaming reply, then takes a new message', async () => {
    let close: () => void = () => {}
    const body = new ReadableStream<Uint8Array>({
      start(c) {
        const enc = new TextEncoder()
        c.enqueue(enc.encode(`data: ${JSON.stringify({ type: 'start', messageId: 'm1' })}\n\ndata: ${JSON.stringify({ type: 'text-start', id: 't1' })}\n\ndata: ${JSON.stringify({ type: 'text-delta', id: 't1', delta: 'Working on it' })}\n\n`))
        close = () => {
          c.enqueue(enc.encode(`data: ${JSON.stringify({ type: 'text-end', id: 't1' })}\n\ndata: ${JSON.stringify({ type: 'finish', finishReason: 'stop' })}\n\ndata: [DONE]\n\n`))
          c.close()
        }
      },
    })
    const calls = api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } },
      {
        [`GET /api/chat/conversations/${CONV}`]: { body: { id: CONV, messages: [{ id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Earlier question' }] }] } },
        [`POST /api/chat/conversations/${CONV}/messages`]: { body, headers: { 'Content-Type': 'text/event-stream' } },
        [`POST /api/chat/conversations/${CONV}/stop`]: () => {
          close()
          return { status: 204 }
        },
      },
    )
    renderApp(`/chat/${CONV}`)
    expect(await (await log()).findByText('Earlier question')).toBeTruthy()
    await waitFor(async () => expect((await composer()).disabled).toBe(false), { timeout: 3000 })
    await userEvent.type(await composer(), 'Go{Enter}')
    expect(await screen.findByText('Working on it', {}, { timeout: 3000 })).toBeTruthy()
    expect((await composer()).disabled).toBe(true)
    await userEvent.click(screen.getByRole('button', { name: 'Stop the reply' }))
    await waitFor(() => expect(calls.count('POST', `/api/chat/conversations/${CONV}/stop`)).toBe(1), { timeout: 3000 })
    await waitFor(async () => expect((await composer()).disabled).toBe(false), { timeout: 3000 })
    expect(screen.getByRole('button', { name: 'Send' })).toBeTruthy()
  })

  it('loads a conversation again on reload, with its reasoning and tool calls', async () => {
    api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } },
      {
        [`GET /api/chat/conversations/${CONV}`]: {
          body: {
            id: CONV,
            messages: [
              { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'What is in this folder?' }] },
              {
                id: 'a1',
                role: 'assistant',
                parts: [
                  { type: 'step-start' },
                  { type: 'reasoning', text: 'List the files first.', state: 'done' },
                  { type: 'dynamic-tool', toolName: 'bash', toolCallId: 't1', state: 'output-available', input: { command: 'ls' }, output: { content: [{ type: 'text', text: 'app.py' }] } },
                  { type: 'text', text: 'One file: app.py.', state: 'done' },
                ],
              },
              { id: 's1', role: 'system', parts: [{ type: 'text', text: 'never shown' }] },
            ],
          },
        },
      },
    )
    renderApp(`/chat/${CONV}`)
    expect(await screen.findByText('One file: app.py.')).toBeTruthy()
    expect((await log()).getByText('What is in this folder?')).toBeTruthy()
    expect(screen.getByRole('button', { name: /bash/ })).toBeTruthy()
    expect(screen.getByRole('button', { name: /Thought for/ })).toBeTruthy()
    expect(screen.queryByText('never shown')).toBeNull()
  })

  it('says a conversation that does not exist is gone, with a way to start again', async () => {
    api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } },
      { [`GET /api/chat/conversations/${CONV}`]: { status: 404, body: { title: 'There is no such conversation.' } } },
    )
    renderApp(`/chat/${CONV}`)
    const gone = await screen.findByRole('alert')
    expect(within(gone).getByText('There is no such conversation.')).toBeTruthy()
    expect(within(gone).getByRole('link', { name: 'Start a new chat' }).getAttribute('href')).toBe('/')
  })

  it('does not create a chat app to reload a conversation when the person has none', async () => {
    const calls = api({ enabled: true, template: 'chat' })
    renderApp(`/chat/${CONV}`)
    const gone = await screen.findByRole('alert')
    expect(within(gone).getByText('There is no such conversation.')).toBeTruthy()
    expect(within(gone).getByRole('link', { name: 'Start a new chat' }).getAttribute('href')).toBe('/')
    expect(calls.calls.filter((c) => c.method !== 'GET')).toEqual([])
  })

  it('keeps a message whose chat app failed to start, and sends it when asked again', async () => {
    let sent: unknown
    api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Stopped' } },
      {
        'POST /api/workspaces/pi-chat/start': [{ status: 503, body: { title: 'No machine has room.' } }, { body: chatApp('Running') }],
        'GET /api/workspaces/pi-chat': { body: chatApp('Running') },
        'GET /api/workspaces/pi-chat/events': { body: { items: [] } },
      },
    )
    const fetchMock = globalThis.fetch as unknown as (input: Request) => Promise<Response>
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const req = input instanceof Request ? input : new Request(new URL(String(input), window.location.origin), init)
      if (req.method === 'POST' && /\/messages$/.test(new URL(req.url).pathname)) {
        sent = await req.json()
        const r = reply('Done.')
        return new Response(r.body as string, { headers: r.headers })
      }
      return fetchMock(req)
    }) as typeof fetch
    renderApp('/')
    await userEvent.type(await composer(), 'First try{Enter}')
    expect(await screen.findByText('No machine has room.')).toBeTruthy()
    expect((await log()).getByText('First try')).toBeTruthy()
    await userEvent.type(await composer(), 'Second try{Enter}')
    expect(await (await log()).findByText('Done.')).toBeTruthy()
    expect(sent).toEqual({ text: 'Second try' })
  })

  it('builds with Pi from the composer’s text', async () => {
    const calls = api({ enabled: true, template: 'chat' }, { 'POST /api/ai/agent/build': { status: 201, body: ws('pi-1', 'Sales chart', 'Starting', stepsAt(0, 'Starting'), { kind: 'pi', template: 'pi' }) } })
    renderApp('/')
    await userEvent.type(await composer(), 'A sales dashboard')
    await userEvent.click(screen.getByRole('button', { name: 'Build with Pi' }))
    await waitFor(() => expect(location()).toBe('/apps/pi-1'))
    expect(calls.calls.find((c) => c.path === '/api/ai/agent/build')?.body).toEqual({ request: 'A sales dashboard' })
  })
})

describe('links in a reply', () => {
  it('opens a link into Tapas at once, and asks before any other', async () => {
    const opened = vi.spyOn(window, 'open').mockReturnValue(null)
    const app = `${window.location.origin}/u/alice/sales/`
    api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } },
      {
        [`GET /api/chat/conversations/${CONV}`]: {
          body: {
            id: CONV,
            messages: [
              { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Build it' }] },
              { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: `Open [Sales](${app}) or read [the docs](https://example.com/docs).`, state: 'done' }] },
            ],
          },
        },
      },
    )
    renderApp(`/chat/${CONV}`)
    await userEvent.click(await (await log()).findByRole('button', { name: 'Sales' }))
    await waitFor(() => expect(opened).toHaveBeenCalledWith(app, '_blank', 'noreferrer'))
    expect(screen.queryByRole('alertdialog')).toBeNull()

    opened.mockClear()
    await userEvent.click((await log()).getByRole('button', { name: 'the docs' }))
    const ask = await screen.findByRole('alertdialog', { name: 'Open this link?' })
    expect(within(ask).getByText('https://example.com/docs')).toBeTruthy()
    expect(opened).not.toHaveBeenCalled()
    await userEvent.click(within(ask).getByRole('button', { name: 'Open link' }))
    expect(opened).toHaveBeenCalledWith('https://example.com/docs', '_blank', 'noreferrer')
    expect(screen.queryByRole('alertdialog')).toBeNull()
    opened.mockRestore()
  })

  it('counts only this address as Tapas', () => {
    expect(ownAddress('/u/alice/sales/')).toBe(true)
    expect(ownAddress(`${window.location.origin}/u/alice/sales/`)).toBe(true)
    expect(ownAddress('https://example.com/u/alice/sales/')).toBe(false)
    expect(ownAddress('javascript:alert(1)')).toBe(false)
  })
})

describe('titleOf', () => {
  it('is the first line, cut to 80 characters', () => {
    expect(titleOf('  Chart sales\nby month')).toBe('Chart sales')
    expect(titleOf('x'.repeat(100))).toHaveLength(80)
  })
})
