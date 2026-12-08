import assert from 'node:assert/strict'
import { mkdtemp, writeFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { run } from './javo-api.mjs'

// A stand-in for the javo API that records what it was asked.
async function server(reply) {
  const seen = []
  const s = createServer((req, res) => {
    const chunks = []
    req.on('data', (c) => chunks.push(c))
    req.on('end', () => {
      const raw = Buffer.concat(chunks)
      seen.push({ method: req.method, url: req.url, auth: req.headers.authorization, type: req.headers['content-type'], length: req.headers['content-length'], body: raw.toString(), raw })
      const [status, text] = reply(req)
      res.writeHead(status, { 'content-type': 'application/json' }).end(text)
    })
  })
  await new Promise((r) => s.listen(0, '127.0.0.1', r))
  return { url: `http://127.0.0.1:${s.address().port}`, seen, close: () => s.close() }
}

function capture() {
  const out = []
  return { out, write: (s) => out.push(s) }
}

test('GET is the default and sends the token', async () => {
  const s = await server(() => [200, '{"id":"alice-1"}'])
  const o = capture()
  const code = await run(['/api/me'], { JAVO_URL: s.url, JAVO_TOKEN: 'javo_x_y' }, o.write)
  s.close()
  assert.equal(code, 0)
  assert.deepEqual([s.seen[0].method, s.seen[0].url, s.seen[0].auth], ['GET', '/api/me', 'Bearer javo_x_y'])
  assert.match(o.out.join(''), /"id": "alice-1"/)
})

test('a method and a JSON body are sent as JSON', async () => {
  const s = await server(() => [201, '{"name":"demo"}'])
  const code = await run(['POST', '/api/workspaces', '{"template":"custom"}'], { JAVO_URL: s.url, JAVO_TOKEN: 't' }, () => {})
  s.close()
  assert.equal(code, 0)
  assert.equal(s.seen[0].method, 'POST')
  assert.equal(s.seen[0].type, 'application/json')
  assert.deepEqual(JSON.parse(s.seen[0].body), { template: 'custom' })
})

test('an error answer prints the problem and fails', async () => {
  const s = await server(() => [422, '{"title":"Pick a template"}'])
  const o = capture()
  const code = await run(['POST', '/api/workspaces', '{}'], { JAVO_URL: s.url, JAVO_TOKEN: 't' }, o.write)
  s.close()
  assert.equal(code, 1)
  assert.match(o.out.join(''), /422/)
  assert.match(o.out.join(''), /Pick a template/)
})

test('a body that is not JSON is refused before anything is sent', async () => {
  const o = capture()
  const code = await run(['POST', '/api/workspaces', '{nope'], { JAVO_URL: 'http://127.0.0.1:9', JAVO_TOKEN: 't' }, o.write)
  assert.equal(code, 2)
  assert.match(o.out.join(''), /not JSON/)
})

test('without JAVO_URL or JAVO_TOKEN it says what is missing', async () => {
  const o = capture()
  assert.equal(await run(['/api/me'], {}, o.write), 2)
  assert.match(o.out.join(''), /JAVO_URL/)
})

test('the token never appears in what is printed', async () => {
  const s = await server(() => [500, '{"title":"boom"}'])
  const o = capture()
  await run(['/api/me'], { JAVO_URL: s.url, JAVO_TOKEN: 'javo_secret_value' }, o.write)
  s.close()
  assert.doesNotMatch(o.out.join(''), /javo_secret_value/)
})

test('the token never goes to another host or outside /api/', async () => {
  const evil = await server(() => [200, '{}'])
  const javo = await server(() => [200, '{}'])
  const port = new URL(evil.url).port
  for (const path of [`//127.0.0.1:${port}/x`, `/\\127.0.0.1:${port}/x`, `/\t/127.0.0.1:${port}/x`, '/healthz', '/api/../u/x']) {
    const o = capture()
    const code = await run([path], { JAVO_URL: javo.url, JAVO_TOKEN: 'javo_FAKE_0123456789abcdef' }, o.write)
    assert.equal(code, 2, `${JSON.stringify(path)}: exit ${code}`)
  }
  evil.close()
  javo.close()
  assert.equal(evil.seen.length, 0)
  assert.equal(javo.seen.length, 0)
})

test('JAVO_API_URL, the gateway inside the cluster, is called instead of the public address', async () => {
  const s = await server(() => [200, '{"id":"alice-1"}'])
  const code = await run(['/api/me'], { JAVO_URL: 'http://127.0.0.1:9', JAVO_API_URL: s.url, JAVO_TOKEN: 't' }, () => {})
  s.close()
  assert.equal(code, 0)
  assert.equal(s.seen[0].url, '/api/me')
})

// In a coding-agent app the token is not in the agent's environment: the
// helper sidecar on JAVO_API_SOCKET adds it, so javo-api sends none.
async function socketServer(reply) {
  const { mkdtempSync } = await import('node:fs')
  const { tmpdir } = await import('node:os')
  const { join } = await import('node:path')
  const seen = []
  const s = createServer((req, res) => {
    const chunks = []
    req.on('data', (c) => chunks.push(c))
    req.on('end', () => {
      const raw = Buffer.concat(chunks)
      seen.push({ method: req.method, url: req.url, auth: req.headers.authorization, host: req.headers.host, type: req.headers['content-type'], body: raw.toString(), raw })
      const [status, text] = reply(req)
      res.writeHead(status, { 'content-type': 'application/json' }).end(text)
    })
  })
  const path = join(mkdtempSync(join(tmpdir(), 'ja-')), 'api.sock')
  await new Promise((r) => s.listen(path, r))
  return { path, seen, close: () => s.close() }
}

test('with JAVO_API_SOCKET it calls the helper on the socket, without a token', async () => {
  const s = await socketServer(() => [200, '{"id":"alice-1"}'])
  const o = capture()
  try {
    const code = await run(['POST', '/api/workspaces', '{"a":1}'], { JAVO_API_SOCKET: s.path, JAVO_URL: 'http://127.0.0.1:9' }, o.write)
    assert.equal(code, 0)
    assert.deepEqual([s.seen[0].method, s.seen[0].url, s.seen[0].auth, s.seen[0].body], ['POST', '/api/workspaces', undefined, '{"a":1}'])
    assert.match(o.out.join(''), /"id": "alice-1"/)
  } finally {
    s.close()
  }
})

test('with JAVO_API_SOCKET an error answer still fails and odd paths are refused', async () => {
  const s = await socketServer(() => [404, '{"title":"nope"}'])
  const o = capture()
  try {
    assert.equal(await run(['/api/nothing'], { JAVO_API_SOCKET: s.path }, o.write), 1)
    assert.match(o.out.join(''), /HTTP 404/)
    for (const path of ['//127.0.0.1:9/x', '/healthz', '/api/../u/x', '/api/\\x']) {
      assert.equal(await run([path], { JAVO_API_SOCKET: s.path }, () => {}), 2, path)
    }
    assert.equal(s.seen.length, 1)
  } finally {
    s.close()
  }
})

test('a body of @FILE sends the picture as it is', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'javo-api-'))
  const file = join(dir, 'card.PNG')
  const bytes = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0xff])
  await writeFile(file, bytes)
  const s = await server(() => [200, '{"name":"demo"}'])
  const code = await run(['PUT', '/api/workspaces/demo/thumbnail', `@${file}`], { JAVO_URL: s.url, JAVO_TOKEN: 't' }, () => {})
  s.close()
  assert.equal(code, 0)
  assert.equal(s.seen[0].type, 'image/png')
  assert.equal(s.seen[0].length, String(bytes.length))
  assert.deepEqual(s.seen[0].raw, bytes)
})

test('a file body that is no picture, or cannot be read, is refused before anything is sent', async () => {
  for (const [arg, want] of [
    ['@notes.svg', /\.png, \.jpg or \.jpeg/],
    ['@/nowhere/card.png', /Cannot read \/nowhere\/card\.png: ENOENT/],
  ]) {
    const o = capture()
    const code = await run(['PUT', '/api/workspaces/demo/thumbnail', arg], { JAVO_URL: 'http://127.0.0.1:9', JAVO_TOKEN: 't' }, o.write)
    assert.equal(code, 2)
    assert.match(o.out.join(''), want)
  }
})

test('with JAVO_API_SOCKET a file body reaches the helper byte for byte', async () => {
  const file = join(await mkdtemp(join(tmpdir(), 'javo-api-')), 'card.jpg')
  const bytes = Buffer.from([0xff, 0xd8, 0xff, 0x00, 0x80, 0xfe])
  await writeFile(file, bytes)
  const s = await socketServer(() => [200, '{"name":"demo"}'])
  try {
    const code = await run(['PUT', '/api/workspaces/demo/thumbnail', `@${file}`], { JAVO_API_SOCKET: s.path }, () => {})
    assert.equal(code, 0)
    assert.equal(s.seen[0].type, 'image/jpeg')
    assert.deepEqual(s.seen[0].raw, bytes)
  } finally {
    s.close()
  }
})
