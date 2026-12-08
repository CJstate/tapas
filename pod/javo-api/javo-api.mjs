#!/usr/bin/env node
// javo-api calls the javo API as the app's owner, with $JAVO_URL and $JAVO_TOKEN.
// In a coding-agent app it calls the credential helper on the unix socket
// $JAVO_API_SOCKET instead, which adds the token: the agent never has it.
//   javo-api /api/me
//   javo-api POST /api/workspaces '{"displayName":"Demo","template":"custom","command":"python -m http.server {{.Port}}"}'
// A body of @FILE sends that PNG or JPEG file, for an app's card picture:
//   javo-api PUT /api/workspaces/demo/thumbnail @card.png
// It prints the answer as indented JSON, exits 1 on an error answer and 2 on a
// usage mistake. The token is sent, never printed.
import { readFile } from 'node:fs/promises'
import { request } from 'node:http'
import { pathToFileURL } from 'node:url'

const METHODS = new Set(['GET', 'POST', 'PUT', 'PATCH', 'DELETE'])
// The files a body of @FILE may be, by extension; the API checks the bytes.
const FILE_TYPES = { png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg' }

export async function run(args, env, write) {
  const usage = (msg) => {
    write(`${msg}\nusage: javo-api [GET|POST|PUT|PATCH|DELETE] /api/PATH [JSON | @FILE.png]\n`)
    return 2
  }
  const socket = env.JAVO_API_SOCKET
  if (!socket && (!env.JAVO_URL || !env.JAVO_TOKEN)) return usage('JAVO_URL and JAVO_TOKEN must be set (they are, inside an app with API access).')
  const [method, path, arg] = METHODS.has((args[0] ?? '').toUpperCase()) ? [args[0].toUpperCase(), args[1], args[2]] : ['GET', args[0], args[1]]
  if (!path || !path.startsWith('/api/')) return usage('Give a path such as /api/me.')
  // The token goes to the javo API only: never to another host (a path such
  // as //host/x or /\host/x resolves to one) nor outside /api/.
  // Inside the cluster the API is at JAVO_API_URL, the gateway's own address.
  const base = socket ? 'http://javo-agent-helper' : env.JAVO_API_URL || env.JAVO_URL
  const url = new URL(path, base)
  if (url.origin !== new URL(base).origin || !url.pathname.startsWith('/api/') || /[\\\s]/.test(path))
    return usage('Give a path on the javo API, such as /api/me.')
  let body = arg
  let headers = {}
  if (arg?.startsWith('@')) {
    const type = FILE_TYPES[arg.split('.').pop().toLowerCase()]
    if (!type) return usage('A file body is a .png, .jpg or .jpeg file.')
    try {
      body = await readFile(arg.slice(1))
    } catch (err) {
      return usage(`Cannot read ${arg.slice(1)}: ${err.code ?? err.message}.`)
    }
    headers = { 'Content-Type': type, 'Content-Length': String(body.length) }
  } else if (arg !== undefined) {
    try {
      JSON.parse(arg)
    } catch {
      return usage('The body is not JSON.')
    }
    headers = { 'Content-Type': 'application/json' }
  }
  let res
  if (socket) {
    res = await viaSocket(socket, url, method, headers, body)
  } else {
    const r = await fetch(url, { method, headers: { Authorization: `Bearer ${env.JAVO_TOKEN}`, ...headers }, body })
    res = { ok: r.ok, status: r.status, text: await r.text() }
  }
  const text = res.text
  let shown = text
  try {
    shown = JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    // Not JSON: print it as it came.
  }
  if (!res.ok) write(`HTTP ${res.status}\n`)
  // Hide the token if an answer ever echoes it (real tokens are long; a
  // short value would blank out ordinary letters).
  write((env.JAVO_TOKEN?.length >= 16 ? shown.replaceAll(env.JAVO_TOKEN, '[token]') : shown) + '\n')
  return res.ok ? 0 : 1
}

// viaSocket sends the request to the helper on the unix socket path.
function viaSocket(path, url, method, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ socketPath: path, path: url.pathname + url.search, method, headers: { Host: url.host, ...headers } }, (res) => {
      let text = ''
      res.setEncoding('utf8')
      res.on('data', (c) => (text += c))
      res.on('end', () => resolve({ ok: res.statusCode >= 200 && res.statusCode < 300, status: res.statusCode, text }))
      res.on('error', reject)
    })
    req.on('error', reject)
    req.end(body)
  })
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  run(process.argv.slice(2), process.env, (s) => process.stdout.write(s)).then(
    (code) => process.exit(code),
    (err) => {
      process.stderr.write(`javo-api: ${err.message}\n`)
      process.exit(1)
    },
  )
}
