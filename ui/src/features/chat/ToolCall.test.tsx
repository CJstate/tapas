import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { DynamicToolUIPart } from 'ai'
import type { Plan } from '../../api'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mockApi, renderIn } from '../../test/api'
import { me, plan } from '../../test/fixtures'
import { StepGroup, ToolNotice, ToolStep, actionName, followUpOf, markOf, toolOf } from './ToolCall'

/** A tool call as a reply shows it: its line among the steps, and what it asks of the person under them. */
function ToolCall({ part, streaming = false, onFollowUp }: { part: DynamicToolUIPart; streaming?: boolean; onFollowUp?: (text: string) => void }) {
  return (
    <>
      <ToolStep part={part} streaming={streaming} />
      <ToolNotice part={part} onFollowUp={onFollowUp} />
    </>
  )
}

afterEach(() => vi.useRealTimers())

const inMinutes = (n: number) => new Date(Date.now() + n * 60_000).toISOString()

const notion = {
  id: 'c1',
  slug: 'notion',
  name: 'Notion',
  catalogId: 'notion',
  connectUrl: '',
  connected: true,
  tools: [
    { name: 'notion__notion-search', mode: 'read' },
    { name: 'notion__notion-create-pages', mode: 'write' },
  ],
}

/** A tool call part as the chat bridge sends it. */
function part(toolName: string, over: Partial<DynamicToolUIPart> & Record<string, unknown> = {}): DynamicToolUIPart {
  return {
    type: 'dynamic-tool',
    toolName,
    toolCallId: 't1',
    state: 'output-available',
    input: { title: 'Notes' },
    output: { content: [{ type: 'text', text: 'done' }] },
    ...over,
  } as DynamicToolUIPart
}

/** Pi, in the person's chat app, asks to create a Notion page. */
const held = (over: Record<string, unknown> = {}) =>
  plan({
    id: 'p4',
    source: 'mcp:pi',
    requestedBy: { app: 'pi-chat', appName: 'pi chat', appKind: 'chat' },
    expiresAt: inMinutes(9),
    planned: {
      action: 'connector-call',
      target: 'notion__notion-create-pages',
      targetName: 'Notion',
      params: { arguments: '{"title":"Notes"}' },
      summary: 'Notion: notion-create-pages',
      destructive: false,
      changes: [{ field: 'title', from: '', to: '"Notes"' }],
    },
    ...over,
  })

const approval = { tapas: { kind: 'approval', planId: 'p4', approveUrl: 'https://tapas.example.org/approvals/p4' } }
const denial = { tapas: { kind: 'denied', message: "Not allowed by the platform's policy: Duplicating Notion pages is turned off." } }

describe('tool names', () => {
  it('tells connector tools, Tapas tools and pi tools apart', () => {
    expect(toolOf('mcp__tapas__notion__notion-search')).toEqual({ tapas: true, connector: 'notion', tool: 'notion-search' })
    expect(toolOf('mcp__tapas__list_workspaces')).toEqual({ tapas: true, tool: 'list_workspaces' })
    expect(toolOf('bash')).toEqual({ tapas: false, tool: 'bash' })
    expect(toolOf('mcp__frames__get_frame')).toEqual({ tapas: false, tool: 'mcp__frames__get_frame' })
  })

  it('says the action in words, without the service name in front', () => {
    expect(actionName('notion-create-pages', 'notion')).toBe('Create pages')
    expect(actionName('post_message', 'slack')).toBe('Post message')
    expect(actionName('notional', 'notion')).toBe('Notional')
    expect(actionName('list_workspaces')).toBe('List workspaces')
  })

  it('reads only marks with their fields', () => {
    expect(markOf(part('x', { toolMetadata: approval }))).toEqual({ kind: 'approval', planId: 'p4' })
    expect(markOf(part('x', { toolMetadata: { tapas: { kind: 'approval' } } }))).toBeUndefined()
    expect(markOf(part('x', { toolMetadata: { tapas: { kind: 'other' } } }))).toBeUndefined()
    expect(markOf(part('x'))).toBeUndefined()
  })
})

describe('ToolCall', () => {
  it("names a connector's call by its service and action, and says it reads", async () => {
    mockApi({ 'GET /api/connectors': { body: { items: [notion] } } })
    renderIn(<ToolCall part={part('mcp__tapas__notion__notion-search')} />)
    const header = await screen.findByRole('button', { name: /Notion: Search/ })
    expect(within(header).getByText('Reads')).toBeTruthy()
    expect(within(header).getByText(', done')).toBeTruthy()
  })

  it('finds the mode of a tool whose - pi wrote as _', async () => {
    mockApi({ 'GET /api/connectors': { body: { items: [notion] } } })
    renderIn(<ToolCall part={part('mcp__tapas__notion__notion_search')} />)
    expect(within(await screen.findByRole('button', { name: /Notion: Search/ })).getByText('Reads')).toBeTruthy()
  })

  it("names pi's own tools as work steps, without asking for connectors", async () => {
    const calls = mockApi({})
    renderIn(<ToolCall part={part('bash')} />)
    expect(await screen.findByRole('button', { name: /Ran a command/ })).toBeTruthy()
    expect(calls.count('GET', '/api/connectors')).toBe(0)
  })

  it('opens a step that wrote a file to the file, named and colored, not to raw input', async () => {
    mockApi({})
    renderIn(<ToolCall part={part('write', { input: { path: '/home/user/app.py', content: 'print("hi")\n' }, output: { content: [{ type: 'text', text: 'Wrote 12 bytes' }] } })} />)
    await userEvent.click(await screen.findByRole('button', { name: /Wrote app\.py/ }))
    const code = await screen.findByRole('region', { name: 'Contents of app.py' })
    expect(code.textContent).toContain('print("hi")')
    expect(screen.queryByText('Input')).toBeNull()
    expect(screen.queryByText(/"path"/)).toBeNull()
  })

  it('opens a step that read a file to what it read, and an edit to the text it put in', async () => {
    mockApi({})
    const { unmount } = renderIn(<ToolCall part={part('read', { input: { path: 'data/sales.csv' }, output: { content: [{ type: 'text', text: 'month,revenue' }] } })} />)
    await userEvent.click(await screen.findByRole('button', { name: /Read sales\.csv/ }))
    expect((await screen.findByRole('region', { name: 'Contents of sales.csv' })).textContent).toContain('month,revenue')
    unmount()
    renderIn(<ToolCall part={part('edit', { input: { path: 'app.py', edits: [{ oldText: 'a', newText: 'x = 1' }, { oldText: 'b', newText: 'y = 2' }] } })} />)
    await userEvent.click(await screen.findByRole('button', { name: /Edited app\.py/ }))
    const edit = await screen.findByRole('region', { name: 'Contents of app.py' })
    expect(edit.textContent).toContain('x = 1')
    expect(edit.textContent).toContain('y = 2')
  })

  it('opens a command to the command and its result', async () => {
    mockApi({})
    renderIn(<ToolCall part={part('bash', { input: { command: 'ls -la' }, output: { content: [{ type: 'text', text: 'app.py' }] } })} />)
    await userEvent.click(await screen.findByRole('button', { name: /Ran ls -la/ }))
    expect(await screen.findByText('Command')).toBeTruthy()
    expect(screen.getByText('Result')).toBeTruthy()
  })

  it('shows a running call as the live box alone, with what pi writes as it comes in, then as one closed line', async () => {
    mockApi({})
    const writing = part('write', { state: 'input-streaming', input: { path: 'app.py', content: 'import os' }, output: undefined })
    const written = part('write', { input: { path: 'app.py', content: 'import os' } })
    function Reply() {
      const [done, setDone] = useState(false)
      return (
        <>
          <ToolCall part={done ? written : writing} streaming />
          <button type="button" onClick={() => setDone(true)}>
            finish
          </button>
        </>
      )
    }
    const { container } = renderIn(<Reply />)
    await waitFor(() => expect(container.querySelector('.work-live-title')?.textContent).toBe('Writing app.py, running'))
    // The box is the step: no line says the same above it.
    expect(screen.queryByRole('button', { name: /Writing app\.py/ })).toBeNull()
    expect(container.querySelector('.work-live-stream')?.textContent).toContain('import os')
    expect(screen.getByText('Writing code')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'finish' }))
    const done = await screen.findByRole('button', { name: /Wrote app\.py\s*, done/ })
    expect(done.getAttribute('aria-expanded')).toBe('false')
    await waitFor(() => expect(container.querySelector('.work-live')).toBeNull())
  })

  it('keeps the live box for the file being written inside a group, with the finished files as cards', async () => {
    mockApi({})
    const done = part('write', { toolCallId: 'w1', input: { path: 'a.py', content: 'x = 1' } })
    const writing = part('write', { toolCallId: 'w2', state: 'input-streaming', input: { path: 'b.py', content: 'import os' }, output: undefined })
    const { container } = renderIn(<StepGroup kind="write" parts={[done, writing]} streaming />)
    // The group is open while one of its steps runs.
    const group = await screen.findByRole('button', { name: /Writing 2 files\s*, running/ })
    expect(group.getAttribute('aria-expanded')).toBe('true')
    // The finished file is its header alone, so the one being written stays in view.
    expect(screen.getByRole('button', { name: /a\.py\s*Python · 1 line/ }).getAttribute('aria-expanded')).toBe('false')
    expect(screen.queryByRole('button', { name: /Writing b\.py/ })).toBeNull()
    expect(container.querySelector('.work-live-title')?.textContent).toBe('Writing b.py, running')
    expect(container.querySelector('.work-live-stream')?.textContent).toContain('import os')
  })

  it('says a call was stopped when its reply ended before it finished', async () => {
    mockApi({})
    renderIn(<ToolCall part={part('bash', { state: 'input-available', input: { command: 'sleep 60' }, output: undefined })} />)
    const head = await screen.findByRole('button', { name: /Running sleep 60\s*, stopped/ })
    expect(head.textContent).toContain('Stopped')
  })

  it('shows a change held for approval as the Approvals card, approves it there, and tells pi to go on', async () => {
    const calls = mockApi({
      'GET /api/me': { body: me },
      'GET /api/connectors': { body: { items: [notion] } },
      'GET /api/plans/p4': { body: held() },
      'POST /api/plans/p4/approve': { body: held({ state: 'applied' }) },
    })
    const followUp = vi.fn()
    renderIn(<ToolCall part={part('mcp__tapas__notion__notion-create-pages', { toolMetadata: approval })} onFollowUp={followUp} />)
    const header = await screen.findByRole('button', { name: /Notion: Create pages/ })
    expect(within(header).getByText('Writes')).toBeTruthy()
    expect(within(header).getByText(', waiting for you')).toBeTruthy()
    const card = await screen.findByRole('article', { name: /run notion-create-pages in Notion/ })
    await userEvent.click(within(card).getByRole('button', { name: 'Run notion-create-pages' }))
    await waitFor(() => expect(calls.count('POST', '/api/plans/p4/approve')).toBe(1))
    expect(await within(card).findByText('Done. Notion took the call.')).toBeTruthy()
    expect(within(header).getByText(', done')).toBeTruthy()
    expect(followUp).toHaveBeenCalledTimes(1)
    expect(followUp.mock.calls[0][0]).toMatch(/^I approved notion-create-pages in Notion, and it ran\./)
  })

  it('shows a change decided elsewhere once it is read again', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const calls = mockApi({
      'GET /api/me': { body: me },
      'GET /api/connectors': { body: { items: [notion] } },
      'GET /api/plans/p4': [{ body: held() }, { body: held({ state: 'rejected' }) }],
    })
    renderIn(<ToolCall part={part('mcp__tapas__notion__notion-create-pages', { toolMetadata: approval })} />)
    const card = await screen.findByRole('article', { name: /run notion-create-pages in Notion/ })
    await act(() => vi.advanceTimersByTimeAsync(5_000))
    expect(await within(card).findByText('Already decided. You declined it. Nothing changed.')).toBeTruthy()
    expect(within(card).queryByRole('button', { name: 'Run notion-create-pages' })).toBeNull()
    // Decided: not read again.
    const reads = calls.count('GET', '/api/plans/p4')
    await act(() => vi.advanceTimersByTimeAsync(10_000))
    expect(calls.count('GET', '/api/plans/p4')).toBe(reads)
  })

  it('shows an expired change as expired, with nothing to approve', async () => {
    mockApi({
      'GET /api/me': { body: me },
      'GET /api/connectors': { body: { items: [notion] } },
      'GET /api/plans/p4': { body: held({ state: 'expired' }) },
    })
    renderIn(<ToolCall part={part('mcp__tapas__notion__notion-create-pages', { toolMetadata: approval })} />)
    const card = await screen.findByRole('article', { name: /run notion-create-pages in Notion/ })
    expect(within(card).getByText(/^Expired\. Nothing changed\./)).toBeTruthy()
    expect(within(card).queryByRole('button', { name: 'Run notion-create-pages' })).toBeNull()
  })

  it("says why the policy blocked a call, apart from a failure, with the policy's words", async () => {
    mockApi({ 'GET /api/connectors': { body: { items: [notion] } } })
    renderIn(
      <ToolCall
        part={part('mcp__tapas__notion__notion-duplicate-page', { state: 'output-error', output: undefined, errorText: denial.tapas.message, toolMetadata: denial })}
       
      />,
    )
    expect(within(await screen.findByRole('button', { name: /Notion: Duplicate page/ })).getByText(', blocked')).toBeTruthy()
    const notice = screen.getByRole('status', { name: "Blocked by the platform's policy" })
    expect(notice.textContent).toContain('Duplicating Notion pages is turned off.')
    expect(notice.textContent).not.toContain('Not allowed by')
    expect(screen.queryByRole('button', { name: /Try again/ })).toBeNull()
  })

  it('shows a failed call as an error, not as blocked', async () => {
    mockApi({ 'GET /api/connectors': { body: { items: [notion] } } })
    renderIn(<ToolCall part={part('mcp__tapas__notion__notion-search', { state: 'output-error', output: undefined, errorText: 'The connector could not be reached.' })} />)
    expect(within(await screen.findByRole('button', { name: /Notion: Search/ })).getByText(', failed')).toBeTruthy()
    expect(screen.queryByRole('status', { name: "Blocked by the platform's policy" })).toBeNull()
  })
})

describe('followUpOf', () => {
  const decided = (over: Partial<Plan>) => plan(over) as Plan
  it('tells pi what the person decided, and nothing while the plan is not decided', () => {
    expect(followUpOf(decided({ state: 'applied' }), 'notes-create-page', 'Notes')).toBe(
      'I approved notes-create-page in Notes, and it ran. Continue with what you were doing.',
    )
    expect(followUpOf(decided({ state: 'rejected' }), 'notes-create-page', 'Notes')).toBe(
      "I declined notes-create-page in Notes. Don't make that change.",
    )
    expect(followUpOf(decided({ state: 'failed', error: 'Notes said no' }), 'notes-create-page', 'Notes')).toBe(
      'I approved notes-create-page in Notes, but it failed: Notes said no.',
    )
    for (const state of ['pending', 'applying', 'expired'] as const) expect(followUpOf(decided({ state }), 't', 'S')).toBeUndefined()
  })
})
