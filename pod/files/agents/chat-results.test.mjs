import assert from 'node:assert/strict'
import { test } from 'node:test'
import extension, { keepMark, markOf } from './chat-results.mjs'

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

test('keeps a plan waiting for approval in the details', () => {
  assert.deepEqual(keepMark(event('tapas', plan)), {
    details: { server: 'tapas', tool: 'notion__notion-create-pages', structuredContent: plan },
  })
})

test('keeps a policy denial in the details', () => {
  assert.deepEqual(keepMark(event('tapas', denied, true))?.details.structuredContent, denied)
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

test('registers the handler on tool_result', () => {
  const on = []
  extension({ on: (name, fn) => on.push([name, fn]) })
  assert.deepEqual(on, [['tool_result', keepMark]])
})
