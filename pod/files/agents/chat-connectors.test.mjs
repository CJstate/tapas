import assert from 'node:assert/strict'
import { test } from 'node:test'
import extension, { blockedReason, COMMAND, connectors, slugOf } from './chat-connectors.mjs'

// pi's extension API, as far as the extension uses it: an active set of
// tools, and the handlers and command it registers.
function fakePi(active) {
  const pi = {
    active: [...active],
    handlers: {},
    commands: {},
    getActiveTools: () => [...pi.active],
    setActiveTools: (names) => {
      pi.active = [...names]
    },
    on: (event, fn) => {
      pi.handlers[event] = fn
    },
    registerCommand: (name, command) => {
      pi.commands[name] = command
    },
  }
  return pi
}

const TOOLS = ['read', 'bash', 'mcp__tapas__slack__search', 'mcp__tapas__slack__post', 'mcp__tapas__github__list_issues', 'mcp__other__slack__search']

test("names a connector's tools by its slug, and no other tool", () => {
  assert.equal(slugOf('mcp__tapas__slack__search'), 'slack')
  assert.equal(slugOf('mcp__tapas__notion__notion-create-pages'), 'notion')
  assert.equal(slugOf('mcp__other__slack__search'), undefined)
  assert.equal(slugOf('mcp__tapas__whoami'), undefined)
  assert.equal(slugOf('mcp__tapas____search'), undefined)
  assert.equal(slugOf('bash'), undefined)
  assert.equal(slugOf(undefined), undefined)
})

test("takes an off connector's tools out of the active set, and puts them back when it is on again", () => {
  const pi = fakePi(TOOLS)
  const c = connectors(pi)
  c.set('slack')
  assert.deepEqual(pi.active, ['read', 'bash', 'mcp__tapas__github__list_issues', 'mcp__other__slack__search'])
  c.set('slack github')
  assert.deepEqual(pi.active, ['read', 'bash', 'mcp__other__slack__search'])
  c.set('github')
  assert.deepEqual([...pi.active].sort(), ['bash', 'mcp__other__slack__search', 'mcp__tapas__slack__post', 'mcp__tapas__slack__search', 'read'])
  c.set('')
  assert.deepEqual([...pi.active].sort(), [...TOOLS].sort())
})

test('leaves the active set alone when nothing changes', () => {
  const pi = fakePi(TOOLS)
  let sets = 0
  const set = pi.setActiveTools
  pi.setActiveTools = (names) => {
    sets++
    set(names)
  }
  const c = connectors(pi)
  c.apply()
  c.set('')
  c.set('notion')
  assert.equal(sets, 0)
  c.set('slack')
  c.apply()
  assert.equal(sets, 1)
})

test('takes out tools a server activated after the list was set', () => {
  const pi = fakePi(['read'])
  const c = connectors(pi)
  c.set('slack')
  pi.active.push('mcp__tapas__slack__search', 'mcp__tapas__github__list_issues')
  c.apply()
  assert.deepEqual(pi.active, ['read', 'mcp__tapas__github__list_issues'])
})

test('blocks a call to a connector that is off, and no other call', () => {
  const c = connectors(fakePi(TOOLS))
  c.set('slack bad-slug')
  assert.deepEqual(c.gate({ toolName: 'mcp__tapas__slack__post' }), { block: true, reason: blockedReason('slack') })
  assert.equal(c.gate({ toolName: 'mcp__tapas__github__list_issues' }), undefined)
  assert.equal(c.gate({ toolName: 'mcp__other__slack__search' }), undefined)
  assert.equal(c.gate({ toolName: 'bash' }), undefined)
  c.set('')
  assert.equal(c.gate({ toolName: 'mcp__tapas__slack__post' }), undefined)
})

test('registers the command the bridge sends, and its handlers', async () => {
  const pi = fakePi(TOOLS)
  extension(pi)
  await pi.commands[COMMAND].handler('github')
  assert.equal(pi.active.includes('mcp__tapas__github__list_issues'), false)
  assert.equal(pi.handlers.tool_call({ toolName: 'mcp__tapas__github__list_issues' }).block, true)
  pi.active.push('mcp__tapas__github__get_issue')
  pi.handlers.before_agent_start()
  assert.equal(pi.active.includes('mcp__tapas__github__get_issue'), false)
  pi.active.push('mcp__tapas__github__get_pr')
  pi.handlers.turn_start()
  assert.equal(pi.active.includes('mcp__tapas__github__get_pr'), false)
})
