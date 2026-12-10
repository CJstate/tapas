// A pi extension the chat's pi loads (chat-start.sh passes it to javo
// chat-bridge, which starts pi with -e). It keeps pi off the connectors the
// person turned off in the chat's composer.
//
// The bridge names them before a message's prompt with the command
// /javo-connectors-off <slug> <slug> ... (internal/chatbridge,
// useConnectors); no slugs turns every connector back on. The list is this
// pi's alone and is not saved: a pi started again has every connector on
// until the bridge says otherwise, which it does before the next prompt.
//
// A connector's tools are the tapas server's, named
// mcp__tapas__<slug>__<tool> (pi-setup.mjs, MCP_ENTRY). While a connector is
// off its tools leave pi's active set, so the model is not told of them, and
// a call to one is blocked, whatever declared it: pi activates an MCP
// server's tools as the server connects, which can be after the list was
// applied.
import { SERVER } from './chat-results.mjs'

/** The command the bridge sets the list with (chatbridge.ConnectorsCommand). */
export const COMMAND = 'javo-connectors-off'

const PREFIX = `mcp__${SERVER}__`
const SLUG = /^[a-z][a-z0-9]{1,30}$/

/** The connector a pi tool belongs to, by its slug, or undefined for any other tool. */
export function slugOf(toolName) {
  if (typeof toolName !== 'string' || !toolName.startsWith(PREFIX)) return undefined
  const rest = toolName.slice(PREFIX.length)
  const cut = rest.indexOf('__')
  const slug = cut > 0 ? rest.slice(0, cut) : ''
  return SLUG.test(slug) ? slug : undefined
}

/** What the model reads when it calls a tool of a connector that is off. */
export const blockedReason = (slug) =>
  `The person turned the ${slug} connector off for this chat, so its tools cannot be used. ` +
  "Don't try again. If you need it, tell them they can turn it on under Connectors, below the message box."

/** The extension's state and handlers for one pi; `pi` is pi's extension API. */
export function connectors(pi) {
  let off = new Set()
  // The tools this extension took out of the active set, to put back.
  const taken = new Set()
  const isOff = (name) => off.has(slugOf(name))

  /** Take the off connectors' tools out of pi's active set, and put back those turned on again. */
  const apply = () => {
    const active = pi.getActiveTools()
    const hide = active.filter(isOff)
    const back = [...taken].filter((name) => !isOff(name))
    if (hide.length === 0 && back.length === 0) return
    for (const name of hide) taken.add(name)
    for (const name of back) taken.delete(name)
    pi.setActiveTools([...new Set([...active.filter((name) => !isOff(name)), ...back])])
  }

  return {
    /** The command's handler: args are the slugs, separated by spaces. */
    set(args) {
      off = new Set(
        String(args ?? '')
          .split(/\s+/)
          .filter((s) => SLUG.test(s)),
      )
      apply()
    },
    apply,
    /** pi's tool_call handler: blocks a call to a connector that is off. */
    gate(event) {
      const slug = slugOf(event?.toolName)
      return slug !== undefined && off.has(slug) ? { block: true, reason: blockedReason(slug) } : undefined
    },
  }
}

export default function (pi) {
  const c = connectors(pi)
  pi.registerCommand(COMMAND, {
    description: 'Tapas: the connectors turned off for this chat (set by the chat, not typed)',
    handler: async (args) => c.set(args),
  })
  // Before each run and each model request: an MCP server that connected
  // since has activated its tools.
  pi.on('before_agent_start', () => c.apply())
  pi.on('turn_start', () => c.apply())
  pi.on('tool_call', (event) => c.gate(event))
}
