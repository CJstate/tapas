import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { AgentStatus, ChatStatus } from '../../api'
import { go, location, mockApi, renderApp, type Reply } from '../../test/api'
import { allReady, me, stepsAt, templates, ws } from '../../test/fixtures'
import { greeting } from './ChatHome'
import { failureOf, ownAddress } from './ChatSession'
import { titleOf } from './shell'

const CONV = '11111111-2222-4333-8444-555555555555'
const ID = /^\/chat\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/

const agent: AgentStatus = { mode: 'platform', template: 'pi', templateName: 'pi', available: true }
const chatApp = (phase: string) =>
  ws('pi-chat', 'pi chat', phase, phase === 'Running' ? allReady() : stepsAt(1, 'Starting'), { template: 'chat', kind: 'chat', url: '/u/alice/pi-chat/' })

/** The hidden chat template, with the starter project pi works in. */
const chatTemplate = { ...templates[0], name: 'chat', displayName: 'pi chat', kind: 'chat', hidden: true, sample: { title: 'Starter project', file: '', command: '' } }

/** Answers every message POST, to whatever conversation id the browser picked, and records the texts sent. */
function answerMessages(text: (n: number) => string, history?: (id: string) => object) {
  const sent: unknown[] = []
  const fetchMock = globalThis.fetch as unknown as (input: Request) => Promise<Response>
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const req = input instanceof Request ? input : new Request(new URL(String(input), window.location.origin), init)
    const path = new URL(req.url).pathname
    if (req.method === 'POST' && /\/api\/chat\/conversations\/[^/]+\/messages$/.test(path)) {
      sent.push(await req.json())
      const r = reply(text(sent.length))
      return new Response(r.body as string, { headers: r.headers })
    }
    const conv = /^\/api\/chat\/conversations\/([^/]+)$/.exec(path)
    if (req.method === 'GET' && conv && history) return Response.json(history(conv[1]))
    return fetchMock(req)
  }) as typeof fetch
  return sent
}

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

type Answer = Reply | ((c: { path: string; body: unknown }) => Reply)

function api(status: ChatStatus | (() => Reply), more: Record<string, Answer | Answer[]> = {}, who: AgentStatus = agent) {
  return mockApi({
    'GET /api/me': { body: me },
    'GET /api/chat/status': typeof status === 'function' ? status : { body: status },
    'GET /api/ai/agent': { body: who },
    'GET /api/workspaces': { body: { items: [] } },
    'GET /api/templates': { body: { items: [...templates, chatTemplate] } },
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
    expect(calls.calls.find((c) => c.method === 'POST' && c.path === '/api/workspaces')?.body).toEqual({ displayName: 'pi chat', template: 'chat', sample: true })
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
    const box = await composer()
    await userEvent.type(box, 'Go')
    await waitFor(() => expect((screen.getByRole('button', { name: 'Send' }) as HTMLButtonElement).disabled).toBe(false), { timeout: 3000 })
    await userEvent.type(box, '{Enter}')
    expect(await screen.findByText('Working on it', {}, { timeout: 3000 })).toBeTruthy()
    // The text box keeps focus while pi replies, and the next message can be typed; Enter does not send it yet.
    expect(box.disabled).toBe(false)
    expect(document.activeElement).toBe(box)
    await userEvent.type(box, 'Next{Enter}')
    expect(box.value).toBe('Next')
    expect(calls.count('POST', `/api/chat/conversations/${CONV}/messages`)).toBe(1)
    await userEvent.click(screen.getByRole('button', { name: 'Stop the reply' }))
    await waitFor(() => expect(calls.count('POST', `/api/chat/conversations/${CONV}/stop`)).toBe(1), { timeout: 3000 })
    await waitFor(() => expect((screen.getByRole('button', { name: 'Send' }) as HTMLButtonElement).disabled).toBe(false), { timeout: 3000 })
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

  it('keeps a message whose chat app failed to start, and sends it and the next when asked again', async () => {
    api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Stopped' } },
      {
        'POST /api/workspaces/pi-chat/start': [{ status: 503, body: { title: 'No machine has room.' } }, { body: chatApp('Running') }],
        'GET /api/workspaces/pi-chat': { body: chatApp('Running') },
        'GET /api/workspaces/pi-chat/events': { body: { items: [] } },
      },
    )
    const sent = answerMessages((n) => `Done ${n}.`)
    renderApp('/')
    await userEvent.type(await composer(), 'First try{Enter}')
    expect(await screen.findByText('No machine has room.')).toBeTruthy()
    expect((await log()).getByText('First try')).toBeTruthy()
    await userEvent.type(await composer(), 'Second try{Enter}')
    expect(await (await log()).findByText('Done 2.', {}, { timeout: 3000 })).toBeTruthy()
    expect(sent).toEqual([{ text: 'First try' }, { text: 'Second try' }])
    expect((await log()).getByText('First try')).toBeTruthy()
  })

  it('does not send the first message again on coming back to its conversation', async () => {
    let conv = ''
    api({ enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } })
    const sent = answerMessages(
      () => 'Deleted.',
      (id) => ({ id, messages: [{ id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Delete old files' }] }, { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'Deleted.', state: 'done' }] }] }),
    )
    renderApp('/')
    await userEvent.type(await composer(), 'Delete old files{Enter}')
    expect(await (await log()).findByText('Deleted.')).toBeTruthy()
    conv = location()
    await userEvent.click(screen.getByRole('link', { name: 'New chat' }))
    await waitFor(() => expect(location()).toBe('/'))
    act(() => go(-1))
    await waitFor(() => expect(location()).toBe(conv))
    expect(await (await log()).findByText('Deleted.')).toBeTruthy()
    expect(sent).toEqual([{ text: 'Delete old files' }])
  })

  it('does not send the first message again after opening another conversation and coming back', async () => {
    const OTHER = '22222222-2222-4333-8444-555555555555'
    api({ enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } })
    const sent = answerMessages(
      () => 'Deleted.',
      (id) => ({
        id,
        messages:
          id === OTHER
            ? [{ id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Chart sales by month' }] }]
            : [{ id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Delete old files' }] }, { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'Deleted.', state: 'done' }] }],
      }),
    )
    renderApp('/')
    await userEvent.type(await composer(), 'Delete old files{Enter}')
    expect(await (await log()).findByText('Deleted.')).toBeTruthy()
    const first = location()
    // Straight to another conversation, as Conversations does, then back.
    act(() => go(`/chat/${OTHER}`))
    expect(await (await log()).findByText('Chart sales by month')).toBeTruthy()
    act(() => go(first))
    expect(await (await log()).findByText('Deleted.')).toBeTruthy()
    await new Promise((r) => setTimeout(r, 100))
    expect(sent).toEqual([{ text: 'Delete old files' }])
  })

  it('shows what was sent since, on reopening a conversation', async () => {
    const saved: object[] = [asked, answered]
    let reads = 0
    api(running)
    answerMessages(
      () => 'Fried dough.',
      (id) => {
        reads++
        return { id, messages: [...saved] }
      },
    )
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.type(await composer(), 'And churros?{Enter}')
    expect(await (await log()).findByText('Fried dough.')).toBeTruthy()
    // Pi saves the exchange; the page leaves, then comes back.
    saved.push({ ...asked, id: 'u2', parts: [{ type: 'text', text: 'And churros?' }] }, { ...answered, id: 'a2', parts: [{ type: 'text', text: 'Fried dough.', state: 'done' }] })
    await userEvent.click(screen.getByRole('link', { name: 'New chat' }))
    await waitFor(() => expect(location()).toBe('/'))
    act(() => go(-1))
    await waitFor(() => expect(location()).toBe(`/chat/${CONV}`))
    const l = await log()
    expect(await l.findByText('Fried dough.')).toBeTruthy()
    expect(l.getByText('And churros?')).toBeTruthy()
    expect(reads).toBe(2)
  })

  it('stays in the conversation when a check of chat’s status fails', { timeout: 10_000 }, async () => {
    let down = false
    api(
      () => (down ? { status: 503, body: { title: 'The gateway is busy.' } } : { body: { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } } }),
      {
        [`GET /api/chat/conversations/${CONV}`]: conv([asked, answered]),
        // The app stopped: the gateway refuses the message, and the page asks for chat's status again.
        [`POST /api/chat/conversations/${CONV}/messages`]: () => {
          down = true
          return { status: 409, body: { title: 'Your chat app is not running. Start it, then try again.', reason: 'ChatNotRunning' } }
        },
      },
    )
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.type(await composer(), 'And churros?{Enter}')
    // A 503 is tried three times, about three seconds, before it shows.
    expect(await screen.findByText('The gateway is busy.', {}, { timeout: 6000 })).toBeTruthy()
    // A move to Apps would follow the failure by a render or two.
    await new Promise((r) => setTimeout(r, 300))
    expect(location()).toBe(`/chat/${CONV}`)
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
    const app = `${window.location.origin}/u/${me.id}/sales/`
    const theirs = `${window.location.origin}/u/bob-bbbbbbbb/report/`
    api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } },
      {
        [`GET /api/chat/conversations/${CONV}`]: {
          body: {
            id: CONV,
            messages: [
              { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Build it' }] },
              { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: `Open [Sales](${app}) or [Bob's report](${theirs}), or read [the docs](https://example.com/docs).`, state: 'done' }] },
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

    // Another person's app on this host asks too.
    opened.mockClear()
    await userEvent.click((await log()).getByRole('button', { name: "Bob's report" }))
    expect(within(await screen.findByRole('alertdialog', { name: 'Open this link?' })).getByText(theirs)).toBeTruthy()
    expect(opened).not.toHaveBeenCalled()
    opened.mockRestore()
  })

  it('counts only this address, and the person’s own apps, as Tapas', () => {
    expect(ownAddress('/u/u-1/sales/', 'u-1')).toBe(true)
    expect(ownAddress(`${window.location.origin}/u/u-1/sales/`, 'u-1')).toBe(true)
    expect(ownAddress('/apps/sales', 'u-1')).toBe(true)
    expect(ownAddress('/u/bob-bbbbbbbb/report/', 'u-1')).toBe(false)
    expect(ownAddress('/u/u-1/sales/', undefined)).toBe(false)
    expect(ownAddress('https://example.com/u/u-1/sales/', 'u-1')).toBe(false)
    expect(ownAddress('javascript:alert(1)', 'u-1')).toBe(false)
    // The gateway routes on the decoded path, so an escaped /u/ is an app's address too.
    expect(ownAddress('/%75/bob-bbbbbbbb/report/', 'u-1')).toBe(false)
    expect(ownAddress('/%75/u-1/sales/', 'u-1')).toBe(true)
    expect(ownAddress('/u/u-1%2F..%2Fbob-bbbbbbbb/report/', 'u-1')).toBe(false)
    expect(ownAddress('/u/u-1/../bob-bbbbbbbb/report/', 'u-1')).toBe(false)
    expect(ownAddress('/%E0%A4%A/', 'u-1')).toBe(false)
  })

  it('asks before opening a link in pi\u2019s reasoning', async () => {
    const opened = vi.spyOn(window, 'open').mockReturnValue(null)
    api(running, {
      [`GET /api/chat/conversations/${CONV}`]: conv([
        asked,
        { id: 'a1', role: 'assistant', parts: [{ type: 'reasoning', text: 'See [the docs](https://example.com/docs).', state: 'done' }, { type: 'text', text: 'Small plates.', state: 'done' }] },
      ]),
    })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.click(screen.getByRole('button', { name: /Thought for/ }))
    await userEvent.click(await (await log()).findByRole('button', { name: 'the docs' }))
    expect(await screen.findByRole('alertdialog', { name: 'Open this link?' })).toBeTruthy()
    expect(opened).not.toHaveBeenCalled()
    opened.mockRestore()
  })
})

const conv = (messages: object[], replying = false) => ({ body: { id: CONV, messages, ...(replying ? { replying: true } : {}) } })
const asked = { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Tell me about tapas' }] }
const answered = { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'Small plates.', state: 'done' }] }
const running = { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Running' } } as const

describe('a conversation that goes wrong, or is reloaded mid-reply', () => {
  it('follows a reply that was streaming when the page reloaded', async () => {
    const calls = api(running, {
      [`GET /api/chat/conversations/${CONV}`]: conv([asked], true),
      [`GET /api/chat/conversations/${CONV}/stream`]: reply('Tapas are small plates.'),
    })
    renderApp(`/chat/${CONV}`)
    const l = await log()
    expect(await l.findByText('Tapas are small plates.')).toBeTruthy()
    expect(l.getAllByText('Tell me about tapas')).toHaveLength(1)
    expect(calls.count('POST', `/api/chat/conversations/${CONV}/messages`)).toBe(0)
  })

  it('shows the saved reply when it ended before it could be followed', async () => {
    api(running, {
      [`GET /api/chat/conversations/${CONV}`]: [conv([asked], true), conv([asked, answered])],
      [`GET /api/chat/conversations/${CONV}/stream`]: { status: 204 },
    })
    renderApp(`/chat/${CONV}`)
    expect(await (await log()).findByText('Small plates.')).toBeTruthy()
  })

  it('starts a chat app that stopped while the page was open, then sends the message', async () => {
    let phase = 'Running'
    const calls = api(
      { enabled: true, template: 'chat' },
      {
        'GET /api/chat/status': () => ({ body: { enabled: true, template: 'chat', app: { name: 'pi-chat', phase } } }),
        [`GET /api/chat/conversations/${CONV}`]: conv([asked, answered]),
        [`POST /api/chat/conversations/${CONV}/messages`]: [
          () => {
            phase = 'Stopped'
            return { status: 409, body: { title: 'Your chat app is not running. Start it, then try again.', reason: 'ChatNotRunning' } }
          },
          reply('Back again.'),
        ],
        'POST /api/workspaces/pi-chat/start': () => {
          phase = 'Running'
          return { body: chatApp('Starting') }
        },
        'GET /api/workspaces/pi-chat': () => ({ body: chatApp(phase) }),
        'GET /api/workspaces/pi-chat/events': { body: { items: [] } },
      },
    )
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.type(await composer(), 'And churros?{Enter}')
    const l = await log()
    expect(await l.findByText('Back again.', {}, { timeout: 3000 })).toBeTruthy()
    expect(calls.count('POST', '/api/workspaces/pi-chat/start')).toBe(1)
    expect(calls.count('POST', `/api/chat/conversations/${CONV}/messages`)).toBe(2)
    expect(l.getAllByText('And churros?')).toHaveLength(1)
    expect(screen.queryByText(/not running/)).toBeNull()
  })

  it.each([
    ['too many replies at once', { status: 429, body: { title: 'Too many conversations are replying at once. Wait for one to finish, then try again.', reason: 'ChatTooMany' } }, /Too many conversations/],
    ['pi failed', { status: 502, body: { title: 'Your chat app did not answer. Try again in a moment.', reason: 'ChatUnavailable' } }, /did not answer/],
    ['the model refused', sse({ type: 'start', messageId: 'm1' }, { type: 'error', errorText: 'The model refused: rate limit reached.' }), /rate limit reached/],
    ['pi stopped mid-reply', sse({ type: 'start', messageId: 'm1' }, { type: 'error', errorText: 'Pi stopped before the reply was finished.' }), /Pi stopped before/],
  ])('says so when %s, and tries again on ask', async (_, first, words) => {
    const calls = api(running, {
      [`GET /api/chat/conversations/${CONV}`]: conv([asked, answered]),
      [`POST /api/chat/conversations/${CONV}/messages`]: [first as Reply, reply('Second time lucky.')],
    })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.type(await composer(), 'And churros?{Enter}')
    expect(await screen.findByText(words)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    const l = await log()
    expect(await l.findByText('Second time lucky.')).toBeTruthy()
    expect(l.getAllByText('And churros?')).toHaveLength(1)
    const sent = calls.calls.filter((c) => c.method === 'POST' && c.path.endsWith('/messages')).map((c) => c.body)
    expect(sent).toEqual([{ text: 'And churros?' }, { text: 'And churros?' }])
  })

  it('reconnects after a dropped connection, with the saved reply', async () => {
    api(running, {
      [`GET /api/chat/conversations/${CONV}`]: [conv([asked, answered]), conv([asked, answered, { ...asked, id: 'u2', parts: [{ type: 'text', text: 'And churros?' }] }, { ...answered, id: 'a2', parts: [{ type: 'text', text: 'Fried dough.', state: 'done' }] }])],
      [`POST /api/chat/conversations/${CONV}/messages`]: () => {
        throw new TypeError('Failed to fetch')
      },
    })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.type(await composer(), 'And churros?{Enter}')
    expect(await screen.findByText('The connection to your chat app dropped.')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Reconnect' }))
    expect(await (await log()).findByText('Fried dough.')).toBeTruthy()
  })

  it('reconnects to a reply that is still streaming, and follows it', async () => {
    const calls = api(running, {
      [`GET /api/chat/conversations/${CONV}`]: [conv([asked, answered]), conv([asked, answered, { ...asked, id: 'u2', parts: [{ type: 'text', text: 'And churros?' }] }], true)],
      [`POST /api/chat/conversations/${CONV}/messages`]: () => {
        throw new TypeError('Failed to fetch')
      },
      [`GET /api/chat/conversations/${CONV}/stream`]: reply('Fried dough.'),
    })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.type(await composer(), 'And churros?{Enter}')
    await userEvent.click(await screen.findByRole('button', { name: 'Reconnect' }))
    expect(await (await log()).findByText('Fried dough.')).toBeTruthy()
    expect(calls.count('GET', `/api/chat/conversations/${CONV}/stream`)).toBe(1)
  })

  it('says a conversation could not load, and loads it on ask', async () => {
    api(running, {
      [`GET /api/chat/conversations/${CONV}`]: [{ status: 502, body: { title: 'Your chat app did not answer. Try again in a moment.', reason: 'ChatUnavailable' } }, conv([asked, answered])],
    })
    renderApp(`/chat/${CONV}`)
    expect(await screen.findByText(/did not answer/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await (await log()).findByText('Small plates.')).toBeTruthy()
    expect(screen.queryByText(/did not answer/)).toBeNull()
    await userEvent.type(await composer(), 'More')
    await waitFor(() => expect((screen.getByRole('button', { name: 'Send' }) as HTMLButtonElement).disabled).toBe(false))
  })

  it('creates the chat app again when it was deleted while the page was open, then sends the message', async () => {
    let app: { name: string; phase: string } | undefined = { name: 'pi-chat', phase: 'Running' }
    const calls = api(
      { enabled: true, template: 'chat' },
      {
        'GET /api/chat/status': () => ({ body: { enabled: true, template: 'chat', ...(app ? { app } : {}) } }),
        [`GET /api/chat/conversations/${CONV}`]: conv([asked, answered]),
        [`POST /api/chat/conversations/${CONV}/messages`]: [
          () => {
            app = undefined
            return { status: 404, body: { title: 'You have no chat app.', reason: 'ChatNoApp' } }
          },
          reply('Made again.'),
        ],
        'POST /api/workspaces': () => {
          app = { name: 'pi-chat', phase: 'Running' }
          return { status: 201, body: chatApp('Starting') }
        },
        'GET /api/workspaces/pi-chat': () => ({ body: chatApp(app?.phase ?? 'Starting') }),
        'GET /api/workspaces/pi-chat/events': { body: { items: [] } },
      },
    )
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.type(await composer(), 'And churros?{Enter}')
    expect(await (await log()).findByText('Made again.', {}, { timeout: 3000 })).toBeTruthy()
    expect(calls.count('POST', '/api/workspaces')).toBe(1)
    expect(calls.count('POST', `/api/chat/conversations/${CONV}/messages`)).toBe(2)
  })

  it('follows the reply another tab is streaming', async () => {
    api(running, {
      [`GET /api/chat/conversations/${CONV}`]: conv([asked, answered]),
      [`POST /api/chat/conversations/${CONV}/messages`]: { status: 409, body: { title: 'A reply is still streaming. Wait for it to finish, or stop it.', reason: 'ChatBusy' } },
      [`GET /api/chat/conversations/${CONV}/stream`]: reply('From the other tab.'),
    })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.type(await composer(), 'And churros?{Enter}')
    expect(await screen.findByText(/still streaming/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Follow the reply' }))
    expect(await (await log()).findByText('From the other tab.')).toBeTruthy()
  })

  it('starts a chat app that failed to start again on ask', async () => {
    const calls = api(
      { enabled: true, template: 'chat', app: { name: 'pi-chat', phase: 'Stopped' } },
      {
        'POST /api/workspaces/pi-chat/start': { body: chatApp('Starting') },
        'GET /api/workspaces/pi-chat': { body: chatApp('Failed') },
        'GET /api/workspaces/pi-chat/events': { body: { items: [] } },
      },
    )
    renderApp(`/chat/${CONV}`)
    expect(await screen.findByText(/did not start/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(calls.count('POST', '/api/workspaces/pi-chat/start')).toBe(2))
  })

  it('names the action for each failure', () => {
    expect(failureOf(new TypeError('Failed to fetch'), undefined).action).toBe('reconnect')
    expect(failureOf(new Error('{"title":"A reply is still streaming."}'), 'ChatBusy')).toMatchObject({ action: 'follow', text: 'A reply is still streaming.' })
    expect(failureOf(new Error('The model refused.'), undefined)).toMatchObject({ action: 'retry', text: 'The model refused.' })
  })
})

describe('past conversations', () => {
  const items = [
    { id: CONV, title: 'Tell me about tapas', createdAt: '2026-12-01T10:00:00Z', updatedAt: '2026-12-01T10:05:00Z' },
    { id: '22222222-2222-4333-8444-555555555555', title: 'Chart sales by month', createdAt: '2026-11-30T10:00:00Z', updatedAt: '2026-11-30T10:05:00Z' },
  ]

  it('lists them newest first and reopens one', async () => {
    api(running, {
      'GET /api/chat/conversations': { body: { items } },
      [`GET /api/chat/conversations/${CONV}`]: conv([asked, answered]),
      'GET /api/chat/conversations/22222222-2222-4333-8444-555555555555': conv([{ ...asked, parts: [{ type: 'text', text: 'Chart sales by month' }] }]),
    })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.click(screen.getByRole('button', { name: 'Past conversations' }))
    const sheet = await screen.findByRole('dialog', { name: 'Conversations' })
    const links = await within(sheet).findAllByRole('link')
    expect(links.map((a) => a.textContent)).toEqual([expect.stringContaining('Tell me about tapas'), expect.stringContaining('Chart sales by month')])
    expect(links[0].getAttribute('aria-current')).toBe('page')
    await userEvent.click(links[1])
    await waitFor(() => expect(location()).toBe('/chat/22222222-2222-4333-8444-555555555555'))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(await (await log()).findByText('Chart sales by month')).toBeTruthy()
  })

  it('says they are kept while the chat app is stopped, and starts it on ask', async () => {
    let phase = 'Stopped'
    // Holds the status check after Start is clicked, so the sheet can be seen in between.
    let held: Promise<unknown> | undefined
    let release = () => {}
    const calls = api(
      { enabled: true, template: 'chat' },
      {
        'GET /api/chat/status': () => ({ body: { enabled: true, template: 'chat', app: { name: 'pi-chat', phase } }, hold: held }),
        'GET /api/chat/conversations': () =>
          phase === 'Running' ? { body: { items } } : { status: 409, body: { title: 'Your chat app is not running.', reason: 'ChatNotRunning' } },
        'POST /api/workspaces/pi-chat/start': () => {
          phase = 'Running'
          return { body: chatApp('Starting') }
        },
        'GET /api/workspaces/pi-chat': () => ({ body: chatApp(phase) }),
        'GET /api/workspaces/pi-chat/events': { body: { items: [] } },
      },
    )
    renderApp('/')
    await userEvent.click(await screen.findByRole('button', { name: 'Past conversations' }))
    const sheet = await screen.findByRole('dialog', { name: 'Conversations' })
    expect(await within(sheet).findByText(/conversations are kept/)).toBeTruthy()
    held = new Promise((r) => (release = () => r(undefined)))
    await userEvent.click(within(sheet).getByRole('button', { name: 'Start your chat app' }))
    // While its status is checked, the sheet says it is starting: there is no second Start.
    expect(await within(sheet).findByText(/Starting your chat app/)).toBeTruthy()
    expect(within(sheet).queryByRole('button', { name: 'Start your chat app' })).toBeNull()
    release()
    expect(await within(sheet).findByText('Chart sales by month', {}, { timeout: 3000 })).toBeTruthy()
    expect(calls.count('POST', '/api/workspaces/pi-chat/start')).toBe(1)
  })
})

describe('a conversation in a pi terminal app', () => {
  const terminalApp = ws('plan-the-sales-dashboard', 'Plan the sales dashboard', 'Starting', stepsAt(1, 'Starting'), { template: 'pi', kind: 'pi' })
  const heldBy = (phase: string, holds = true) => ({ name: 'plan-the-sales-dashboard', displayName: 'Plan the sales dashboard', phase, holds })
  const fromTerminal = { id: 'a2', role: 'assistant', parts: [{ type: 'text', text: 'Done in the terminal.', state: 'done' }] }

  it('opens the conversation in a terminal app from the header, and opens its page', async () => {
    const calls = api(running, {
      [`GET /api/chat/conversations/${CONV}`]: conv([asked, answered]),
      [`POST /api/chat/conversations/${CONV}/terminal`]: { body: terminalApp },
      'GET /api/workspaces/plan-the-sales-dashboard': { body: terminalApp },
      'GET /api/workspaces/plan-the-sales-dashboard/events': { body: { items: [] } },
    })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.click(await screen.findByRole('button', { name: 'Open in terminal' }))
    await waitFor(() => expect(location()).toBe('/apps/plan-the-sales-dashboard'))
    expect(calls.count('POST', `/api/chat/conversations/${CONV}/terminal`)).toBe(1)
  })

  it('offers no terminal before pi has replied', async () => {
    api(running, { [`GET /api/chat/conversations/${CONV}`]: conv([asked]) })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Tell me about tapas')
    expect(screen.queryByRole('button', { name: 'Open in terminal' })).toBeNull()
  })

  it('says why the terminal did not open', async () => {
    api(running, {
      [`GET /api/chat/conversations/${CONV}`]: conv([asked, answered]),
      [`POST /api/chat/conversations/${CONV}/terminal`]: { status: 409, body: { title: 'A reply is still streaming. Wait for it to finish, or stop it.', reason: 'ChatBusy' } },
    })
    renderApp(`/chat/${CONV}`)
    await (await log()).findByText('Small plates.')
    await userEvent.click(await screen.findByRole('button', { name: 'Open in terminal' }))
    expect(await screen.findByText('A reply is still streaming. Wait for it to finish, or stop it.')).toBeTruthy()
    expect(location()).toBe(`/chat/${CONV}`)
  })

  it('shows a held conversation read-only, and resumes it here once the terminal app has stopped', async () => {
    let phase = 'Running'
    const calls = api(running, {
      [`GET /api/chat/conversations/${CONV}`]: () =>
        phase === 'Stopped'
          ? { body: { id: CONV, messages: [asked, answered, fromTerminal], terminal: heldBy('Stopped', false) } }
          : { body: { id: CONV, messages: [asked, answered, fromTerminal], terminal: heldBy(phase) } },
      'POST /api/workspaces/plan-the-sales-dashboard/stop': () => {
        phase = 'Stopping'
        return { body: { ...terminalApp, phase: 'Stopping' } }
      },
    })
    renderApp(`/chat/${CONV}`)
    const l = await log()
    expect(await l.findByText('Done in the terminal.')).toBeTruthy()
    expect(l.getByText('This conversation continues in Plan the sales dashboard.')).toBeTruthy()
    expect(l.getByRole('link', { name: 'Open Plan the sales dashboard' }).getAttribute('href')).toBe('/apps/plan-the-sales-dashboard')
    // Nothing can be sent while the terminal app has it.
    const box = await composer()
    expect(box.placeholder).toBe('Resume here to send a message')
    await userEvent.type(box, 'more')
    expect((screen.getByRole('button', { name: 'Send' }) as HTMLButtonElement).disabled).toBe(true)
    // The header opens the terminal app instead.
    expect(await screen.findByRole('button', { name: 'Open terminal' })).toBeTruthy()

    await userEvent.click(l.getByRole('button', { name: 'Resume here' }))
    const dialog = await screen.findByRole('alertdialog', { name: 'Resume here?' })
    expect(within(dialog).getByText('This stops Plan the sales dashboard. Work pi is doing there ends.')).toBeTruthy()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Stop and resume here' }))
    expect(await l.findByRole('button', { name: 'Stopping the terminal app…' })).toBeTruthy()
    expect(calls.count('POST', '/api/workspaces/plan-the-sales-dashboard/stop')).toBe(1)

    // Its pod is gone: chat has the conversation again, with what the terminal added.
    phase = 'Stopped'
    await waitFor(() => expect(l.queryByText('This conversation continues in Plan the sales dashboard.')).toBeNull(), { timeout: 6000 })
    expect(l.getByText('Done in the terminal.')).toBeTruthy()
    expect((await composer()).placeholder).toBe('Ask pi to build or explain something')
  }, 10_000)

  it('names the action for a message refused because a terminal app took the conversation', () => {
    const err = Object.assign(new Error('x'), { responseBody: JSON.stringify({ title: 'This conversation continues in the terminal app "Plan".', reason: 'ChatHeld' }) })
    expect(failureOf(err, 'ChatHeld')).toMatchObject({ label: 'Show the conversation', action: 'reconnect' })
  })
})

describe('titleOf', () => {
  it('is the first line, cut to 80 characters', () => {
    expect(titleOf('  Chart sales\nby month')).toBe('Chart sales')
    expect(titleOf('x'.repeat(100))).toHaveLength(80)
  })
})
