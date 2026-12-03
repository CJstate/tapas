// A pi extension the chat's pi loads (chat-start.sh passes it to javo
// chat-bridge, which starts pi with -e). It keeps the mark of a Tapas tool's
// result in the result's details: a plan waiting for approval, or a call the
// policy denied. Pi gives the bridge an MCP result's structured content as
// the tool runs, but saves only content and details with the conversation,
// so without this a reloaded conversation could not show either state.
//
// Only the tapas server's results are kept, and only those two marks, so a
// connector's own structured results (a search's hits) are not saved twice.

// SERVER is the name pi-setup.mjs gives Tapas's MCP endpoint in mcp.json.
export const SERVER = 'tapas'

/** The mark in an MCP result's structured content, or undefined when it has none. */
export function markOf(structured) {
  if (structured === null || typeof structured !== 'object' || Array.isArray(structured)) return undefined
  if (structured.state === 'awaiting_approval' && typeof structured.planId === 'string' && structured.planId) return structured
  if (structured.outcome === 'denied_policy' && typeof structured.message === 'string') return structured
  return undefined
}

/**
 * pi's tool_result handler: details with the mark added, or undefined to
 * leave the result as it is. Pi's MCP adapter puts the server's whole result
 * ({content, structuredContent, isError}) in the event's structuredContent.
 */
export function keepMark(event) {
  const details = event?.details
  if (!details || details.server !== SERVER) return undefined
  const mark = markOf(event.structuredContent?.structuredContent)
  if (!mark) return undefined
  return { details: { ...details, structuredContent: mark } }
}

export default function (pi) {
  pi.on('tool_result', keepMark)
}
