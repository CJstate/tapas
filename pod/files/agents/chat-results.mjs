// A pi extension the chat's pi loads (chat-start.sh passes it to javo
// chat-bridge, which starts pi with -e). It keeps the mark of a Tapas tool's
// result in the result's details: a plan waiting for approval, or a call the
// policy denied. Pi gives the bridge an MCP result's structured content as
// the tool runs, but saves only content and details with the conversation,
// so without this a reloaded conversation could not show either state.
//
// Only the tapas server's results are kept, and only those two marks, so a
// connector's own structured results (a search's hits) are not saved twice.
//
// The chat asks Tapas to keep a write that needs approval open until the
// person decides (pi-setup.mjs, HOLD_HEADERS). Tapas then tells of the plan
// in the call's progress, which pi gives as tool_execution_update, and the
// call's result is what the approved call answered, with no mark. The plan
// is remembered from the update and kept in the result's details as
// {planId, state: "held"}, so a reloaded conversation shows where the
// person decided.
//
// A plan the call was answered with instead (Tapas could not hold it) also
// gets a note for the model (HELD_NOTE): the chat shows the change as a
// card to decide on, and tells pi what the person decided, so pi should not
// send the approve link or ask for a reply.

// SERVER is the name pi-setup.mjs gives Tapas's MCP endpoint in mcp.json.
export const SERVER = 'tapas'

// HELD_NOTE follows a held plan's result in what the model reads.
export const HELD_NOTE =
  'The person sees this change in the chat as a card with Approve and Decline, under your message. ' +
  "Don't send them the approve link. Say in a sentence that it waits for their approval there. " +
  'When they decide, you get a message saying what they decided; go on from it.'

/** The mark in an MCP result's structured content, or undefined when it has none. */
export function markOf(structured) {
  if (structured === null || typeof structured !== 'object' || Array.isArray(structured)) return undefined
  if (structured.state === 'awaiting_approval' && typeof structured.planId === 'string' && structured.planId) return structured
  if (structured.outcome === 'denied_policy' && typeof structured.message === 'string') return structured
  return undefined
}

/** The plans of the calls Tapas holds open now, by pi's tool call id. */
const held = new Map()

/**
 * pi's tool_execution_update handler: remembers the plan a Tapas call is
 * held for. Pi's MCP adapter gives a progress notification's message as the
 * update's one text block, and Tapas's message is the plan as JSON.
 */
export function noteHeld(event) {
  const partial = event?.partialResult
  if (!event?.toolCallId || partial?.details?.server !== SERVER) return
  let mark
  try {
    mark = markOf(JSON.parse(partial.content?.[0]?.text))
  } catch {
    return
  }
  if (mark?.state === 'awaiting_approval') held.set(event.toolCallId, mark.planId)
}

/**
 * pi's tool_result handler: details with the mark added, and for a plan the
 * call was answered with the content with HELD_NOTE after it, or undefined
 * to leave the result as it is. Pi's MCP adapter puts the server's whole
 * result ({content, structuredContent, isError}) in the event's
 * structuredContent. The result of a call that was held has no mark of its
 * own: its details get {planId, state: "held"}.
 */
export function keepMark(event) {
  const planId = held.get(event?.toolCallId)
  held.delete(event?.toolCallId)
  const details = event?.details
  if (!details || details.server !== SERVER) return undefined
  const mark = markOf(event.structuredContent?.structuredContent)
  if (!mark) return planId ? { details: { ...details, structuredContent: { planId, state: 'held' } } } : undefined
  const out = { details: { ...details, structuredContent: mark } }
  if (mark.state === 'awaiting_approval') out.content = [...(event.content ?? []), { type: 'text', text: HELD_NOTE }]
  return out
}

export default function (pi) {
  pi.on('tool_execution_update', noteHeld)
  pi.on('tool_result', keepMark)
}
