import type { DynamicToolUIPart, ToolUIPart } from 'ai'
import { Link } from 'react-router'
import type { Plan } from '../../api'
import { Tool, ToolContent, ToolHeader, ToolInput, ToolOutput } from '@/components/ai-elements/tool'
import { Banner } from '../../components/Banner'
import { ConnectorLogo } from '../../components/KindLogo'
import { problemText } from '../../lib/http'
import { useMyConnectors } from '../../lib/queries'
import { usePlan } from '../ai/ai'
import { ApprovalCard } from '../approvals/ApprovalCard'
import { useToast } from '../approvals/parts'
import { stepTitle } from './steps'

/** The start of the name pi gives a tool of Tapas's MCP endpoint (pi-setup.mjs names the server tapas). */
const TAPAS = 'mcp__tapas__'

/** What the chat bridge marked a Tapas tool call as (internal/chatbridge, toolMetadata). */
export type Mark = { kind: 'approval'; planId: string } | { kind: 'denied'; message: string }

/** The bridge's mark on a tool call, or undefined when it has none. */
export function markOf(p: DynamicToolUIPart): Mark | undefined {
  const t = (p.toolMetadata as { tapas?: Record<string, unknown> } | undefined)?.tapas
  if (!t) return undefined
  if (t.kind === 'approval' && typeof t.planId === 'string' && t.planId) return { kind: 'approval', planId: t.planId }
  if (t.kind === 'denied' && typeof t.message === 'string') return { kind: 'denied', message: t.message }
  return undefined
}

/**
 * What a tool is, from the name pi gives it: one of Tapas's, a connector's
 * when the name is mcp__tapas__<slug>__<tool> (the broker's slug__tool), or
 * pi's own (bash, read).
 */
export function toolOf(name: string): { tapas: boolean; connector?: string; tool: string } {
  if (!name.startsWith(TAPAS)) return { tapas: false, tool: name }
  const rest = name.slice(TAPAS.length)
  const i = rest.indexOf('__')
  return i > 0 ? { tapas: true, connector: rest.slice(0, i), tool: rest.slice(i + 2) } : { tapas: true, tool: rest }
}

/** A tool's name in words, without its service's name in front: notion-create-pages in notion is "Create pages". */
export function actionName(tool: string, slug?: string): string {
  let t = tool
  if (slug && t.toLowerCase().startsWith(slug.toLowerCase()) && /[-_]/.test(t.charAt(slug.length))) t = t.slice(slug.length + 1)
  const words = t.replace(/[-_]+/g, ' ').trim()
  return words.charAt(0).toUpperCase() + words.slice(1)
}

/** Pi writes a tool's - as _ in the names it gives the model, so notes__notes-search is called notes__notes_search. */
function sameTool(a: string, b: string): boolean {
  return a.replaceAll('-', '_') === b.replaceAll('-', '_')
}

/** The policy's words without the lead-in the broker puts before them. */
function reasonOf(message: string): string {
  return message.replace(/^Not allowed by the platform's policy:\s*/, '')
}

/**
 * What the chat tells pi once the person decides a held change in the
 * chat, so pi goes on: pi only learned the change was held. Undefined for
 * a plan not decided yet, still applying or expired.
 */
export function followUpOf(p: Plan, tool: string, service: string): string | undefined {
  switch (p.state) {
    case 'applied':
      return `I approved ${tool} in ${service}, and it ran.${p.message ? ` ${p.message}` : ''} Continue with what you were doing.`
    case 'rejected':
      return `I declined ${tool} in ${service}. Don't make that change.`
    case 'failed':
      return `I approved ${tool} in ${service}, but it failed: ${p.error || 'no reason given'}.`
    default:
      return undefined
  }
}

/**
 * A tool call in a reply. A connector's call says which service it reaches
 * and whether it reads or writes. A change held for approval shows the same
 * card the Approvals page does, to decide here. A call the policy denied
 * says why, apart from calls that failed.
 */
export function ToolCall({ part, output, onFollowUp }: { part: DynamicToolUIPart; output: unknown; onFollowUp?: (text: string) => void }) {
  const mark = markOf(part)
  const t = toolOf(part.toolName)
  const connectors = useMyConnectors({ enabled: t.connector !== undefined }).data
  const conn = t.connector !== undefined ? connectors?.find((c) => c.slug === t.connector) : undefined
  const mode = conn?.tools?.find((x) => sameTool(x.name, `${t.connector}__${t.tool}`))?.mode ?? (mark?.kind === 'approval' && t.connector ? 'write' : undefined)
  const plan = usePlan(mark?.kind === 'approval' ? mark.planId : '', { watch: true })

  const action = actionName(t.tool, t.connector)
  const service = conn?.name ?? t.connector
  const running = part.state === 'input-streaming' || part.state === 'input-available'
  const title = !t.tapas ? stepTitle(part.toolName, part.input, running) : service ? `${service}: ${action}` : `Tapas: ${action}`
  let state: ToolUIPart['state'] = part.state
  if (mark?.kind === 'denied') state = 'output-denied'
  else if (mark?.kind === 'approval') state = !plan.data || plan.data.state === 'pending' ? 'approval-requested' : 'approval-responded'

  return (
    <div className="chat-tool">
      <Tool>
        <ToolHeader
          title={title}
          name={part.toolName}
          state={state}
          input={part.input}
          icon={conn ? <ConnectorLogo catalogId={conn.catalogId} inline /> : undefined}
          extra={mode && <span className="chat-tool-mode">{mode === 'write' ? 'Writes' : 'Reads'}</span>}
        />
        <ToolContent>
          <ToolInput input={part.input} />
          <ToolOutput output={output} errorText={part.state === 'output-error' ? part.errorText : undefined} />
        </ToolContent>
      </Tool>
      {mark?.kind === 'denied' && (
        <Banner tone="warn" title="Blocked by the platform's policy">
          {reasonOf(mark.message)} Asking again will not help. Change the request, or ask an admin about the policy.
        </Banner>
      )}
      {mark?.kind === 'approval' && (
        <Approval
          id={mark.planId}
          plan={plan}
          onDecided={(p) => {
            const text = followUpOf(p, t.tool, service ?? 'Tapas')
            if (text) onFollowUp?.(text)
          }}
        />
      )}
    </div>
  )
}

/** The change waiting for the person, as the Approvals page shows it, read again until it is decided. */
function Approval({ id, plan, onDecided }: { id: string; plan: ReturnType<typeof usePlan>; onDecided: (p: Plan) => void }) {
  const toast = useToast()
  if (plan.isError) {
    return (
      <Banner tone="warn" title="This change waits for your approval">
        {problemText(plan.error)} <Link to={`/approvals/${id}`}>Open it in Approvals</Link>
      </Banner>
    )
  }
  if (!plan.data) return <p className="muted">Loading the change</p>
  return (
    <div className="rq-stack chat-approval">
      <ApprovalCard plan={plan.data} toast={toast.show} onDecided={onDecided} />
      {toast.node}
    </div>
  )
}
