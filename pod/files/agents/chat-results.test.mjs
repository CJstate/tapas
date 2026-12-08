import assert from 'node:assert/strict'
import { test } from 'node:test'
import extension, { HELD_NOTE, keepMark, markOf, noteHeld } from './chat-results.mjs'

// An MCP tool's tool_result event as pi's MCP adapter gives it.
const event = (server, structured, isError = false) => ({
  type: 'tool_result',
  toolName: `mcp__${server}__notion__notion-create-pages`,
  content: [{ type: 'text', text: 'shown to the model' }],
  details: { server, tool: 'notion__notion-create-pages' },
  structuredContent: { content: [], structuredContent: structured, ...(isError ? { isError: true } : {}) },
  isError,
})

const plan = { planId: 'p-1', state: 'awaiting_approval', approveUrl: 'https://tapas.example.org/approvals/p-1' }
const denied = { outcome: 'denied_policy', message: "Not allowed by the platform's policy: No duplicates." }

test('keeps a plan waiting for approval in the details, and tells the model the chat shows it', () => {
  assert.deepEqual(keepMark(event('tapas', plan)), {
    details: { server: 'tapas', tool: 'notion__notion-create-pages', structuredContent: plan },
    content: [
      { type: 'text', text: 'shown to the model' },
      { type: 'text', text: HELD_NOTE },
    ],
  })
})

test("keeps a policy denial in the details, and leaves the model's text as it is", () => {
  const out = keepMark(event('tapas', denied, true))
  assert.deepEqual(out?.details.structuredContent, denied)
  assert.equal(out?.content, undefined)
})

test("leaves other results alone, and other servers' marks", () => {
  assert.equal(keepMark(event('tapas', { results: [{ id: 'page' }] })), undefined)
  assert.equal(keepMark(event('tapas', undefined)), undefined)
  assert.equal(keepMark(event('elsewhere', plan)), undefined)
  assert.equal(keepMark({ type: 'tool_result', toolName: 'bash', details: undefined }), undefined)
})

test('marks need their fields', () => {
  assert.equal(markOf({ state: 'awaiting_approval' }), undefined)
  assert.equal(markOf({ state: 'awaiting_approval', planId: '' }), undefined)
  assert.equal(markOf({ outcome: 'denied_policy' }), undefined)
  assert.equal(markOf([plan]), undefined)
  assert.equal(markOf(null), undefined)
})

// A progress notification of a held call, as pi's MCP adapter gives it.
const update = (server, text, toolCallId = 'call-1') => ({
  type: 'tool_execution_update',
  toolCallId,
  toolName: `mcp__${server}__notion__notion-create-pages`,
  partialResult: { content: [{ type: 'text', text }], details: { server, tool: 'notion__notion-create-pages' } },
})

test('keeps the plan a call was held for in the details of its result, once', () => {
  noteHeld(update('tapas', JSON.stringify(plan)))
  // Tapas says it again while the call waits.
  noteHeld(update('tapas', JSON.stringify(plan)))
  const result = { ...event('tapas', { id: 'page' }), toolCallId: 'call-1' }
  assert.deepEqual(keepMark(result), {
    details: { server: 'tapas', tool: 'notion__notion-create-pages', structuredContent: { planId: 'p-1', state: 'held' } },
  })
  assert.equal(keepMark(result), undefined)
})

test('keeps the plan of a held call the person declined', () => {
  noteHeld(update('tapas', JSON.stringify(plan), 'call-2'))
  const out = keepMark({ ...event('tapas', undefined, true), toolCallId: 'call-2' })
  assert.deepEqual(out?.details.structuredContent, { planId: 'p-1', state: 'held' })
  assert.equal(out?.content, undefined)
})

test("takes no plan from other progress, or another server's", () => {
  noteHeld(update('tapas', 'Progress 1/3', 'call-3'))
  noteHeld(update('tapas', JSON.stringify(denied), 'call-3'))
  noteHeld(update('elsewhere', JSON.stringify(plan), 'call-3'))
  noteHeld({ type: 'tool_execution_update', toolCallId: 'call-3' })
  assert.equal(keepMark({ ...event('tapas', { id: 'page' }), toolCallId: 'call-3' }), undefined)
})

test('registers the handlers', () => {
  const on = []
  extension({ on: (name, fn) => on.push([name, fn]) })
  assert.deepEqual(on, [
    ['tool_execution_update', noteHeld],
    ['tool_result', keepMark],
  ])
})
