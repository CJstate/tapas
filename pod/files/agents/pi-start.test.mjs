import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'

const dir = import.meta.dirname
const temp = () => mkdtempSync(join(tmpdir(), 'pi-start-'))

// start runs pi-start.sh as the agent's tmux window would, with a pi and a
// bash that only log their arguments, and node running this folder's
// pi-setup.mjs in place of the image's. It returns pi's arguments.
function start(home, env = {}) {
  const bin = temp()
  const log = join(bin, 'calls')
  const stub = (name, body) => writeFileSync(join(bin, name), `#!/bin/sh\n${body}\n`, { mode: 0o755 })
  stub('node', `a=$1; shift; [ "$a" = /opt/javo/agents/pi-setup.mjs ] && a=${join(dir, 'pi-setup.mjs')}; exec ${process.execPath} "$a" "$@"`)
  stub('pi', `for a; do printf '[%s]' "$a"; done >>${log}; echo >>${log}`)
  stub('bash', 'exit 0')
  execFileSync('sh', [join(dir, 'pi-start.sh')], {
    env: { PATH: `${bin}:${process.env.PATH}`, HOME: home, HOSTNAME: 'pi-app-1', ...env },
  })
  return readFileSync(log, 'utf8').trim()
}

const THEME = '[--use-theme][light/dark]'

// The first prompt is sent once; every later start reopens pi's most recent
// session in the folder (pi 1.4.0 --continue, which starts a new session
// when the folder has none), so a restarted app shows its conversation.
test('sends the first prompt once, then continues the session', () => {
  const home = temp()
  const env = { JAVO_AGENT_PROMPT: 'add a README' }
  assert.equal(start(home, env), `${THEME}[--][add a README]`)
  assert.equal(start(home, env), `${THEME}[--continue]`)
})

test('continues the session of an app with no first prompt', () => {
  assert.equal(start(temp()), `${THEME}[--continue]`)
})

const CONV = '0f1e2d3c-4b5a-4697-8877-665544332211'

// An app opened from a chat conversation opens that conversation's session
// file on every start, the first included: it never sends a prompt nor
// continues another session.
test('opens the chat conversation on every start', () => {
  const home = temp()
  const sessions = join(home, '.pi', 'agent', 'chat-sessions')
  mkdirSync(sessions, { recursive: true })
  const file = join(sessions, `2026-12-01T10-00-00-000Z_${CONV}.jsonl`)
  writeFileSync(join(sessions, '2026-12-01T09-00-00-000Z_11111111-2222-4333-8444-555555555555.jsonl'), '{}\n')
  writeFileSync(file, '{}\n')
  const env = { JAVO_AGENT_CONVERSATION: CONV }
  assert.equal(start(home, env), `${THEME}[--session][${file}]`)
  assert.equal(start(home, env), `${THEME}[--session][${file}]`)
})

test('starts a new session when the chat conversation is gone', () => {
  assert.equal(start(temp(), { JAVO_AGENT_CONVERSATION: CONV }), THEME)
})

test('ignores a conversation id that is not one', () => {
  const home = temp()
  const sessions = join(home, '.pi', 'agent', 'chat-sessions')
  mkdirSync(sessions, { recursive: true })
  writeFileSync(join(sessions, 'x_*.jsonl'), '{}\n')
  assert.equal(start(home, { JAVO_AGENT_CONVERSATION: '*' }), THEME)
  assert.equal(start(home, { JAVO_AGENT_CONVERSATION: '0f1e2d3c-4b5a-4697-8877-66554433221/' }), THEME)
})
