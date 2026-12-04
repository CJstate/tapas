import {
  Ban,
  Bot,
  Clock,
  CornerDownRight,
  FileCode2,
  ListChecks,
  Plug,
  ShieldAlert,
  SlidersHorizontal,
  User,
  UserCheck,
  Users,
  Wrench,
  type LucideIcon,
} from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import type { PolicyCondition, PolicyRule, PolicyTrace } from '../../../api'
import { CopyButton } from '../../../components/CopyButton'

type Kind = NonNullable<PolicyCondition['kind']>

const KINDS: Record<Kind, { label: string; icon: LucideIcon }> = {
  connector: { label: 'Connector', icon: Plug },
  tool: { label: 'Tool', icon: Wrench },
  mode: { label: 'Mode', icon: SlidersHorizontal },
  person: { label: 'Person', icon: User },
  group: { label: 'Group', icon: Users },
  agent: { label: 'Agent', icon: Bot },
  approval: { label: 'Approval', icon: UserCheck },
  phase: { label: 'Phase', icon: Clock },
}

/** What a rule does once every check holds. */
const OUTCOMES: Record<PolicyRule['effect'], { title: string; body: string; icon: LucideIcon }> = {
  deny: { title: 'Blocked', body: 'The call does not run. The agent is told why.', icon: Ban },
  require_approval: { title: 'Waits for approval', body: 'The person approves the call in the browser or in chat before it runs.', icon: ShieldAlert },
}

const Chips = ({ values }: { values: string[] }) => (
  <span className="pflow-chips">
    {values.map((v) => (
      <code key={v} className="pflow-chip">
        {v}
      </code>
    ))}
  </span>
)

const or = (names: string[]) => (names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} or ${names.at(-1)}`)

/** A check's label, icon and headline, as the flow shows it. */
export function checkView(c: PolicyCondition, connectorName: (slug: string) => string): { label: string; icon: LucideIcon; head: ReactNode } {
  const values = c.values ?? []
  if (!c.kind) {
    return c.rego
      ? { label: 'Rego', icon: FileCode2, head: c.text || <code className="pflow-rego">{c.rego}</code> }
      : { label: 'Check', icon: ListChecks, head: c.text }
  }
  const { label, icon } = KINDS[c.kind]
  switch (c.kind) {
    case 'connector': {
      const names = or(values.map(connectorName))
      return { label, icon, head: c.negated ? `The call does not go to ${names}` : `The call goes to ${names}` }
    }
    case 'tool':
      return {
        label,
        icon,
        head: (
          <>
            {c.negated ? (values.length > 1 ? 'The tool is none of' : 'The tool is not') : values.length > 1 ? 'The tool is one of' : 'The tool is'}
            <Chips values={values} />
          </>
        ),
      }
    case 'group':
      return {
        label,
        icon,
        head: (
          <>
            {c.negated ? 'The person is not in the group' : 'The person is in the group'}
            <Chips values={values} />
          </>
        ),
      }
    case 'approval':
      return { label, icon, head: c.negated ? 'Nobody has approved this call yet' : 'A person approved this call' }
    default:
      return { label, icon, head: c.text }
  }
}

const reducedMotion = () => typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches

type StepState = 'held' | 'failed' | 'skipped' | 'unknown'

/** Each check's state in a trace; with custom.when, which has none, every check is as the rule went. */
function statesOf(trace: PolicyTrace, n: number): StepState[] {
  const known = ['held', 'failed', 'skipped', 'unknown']
  const checks = (trace.checks ?? []).filter((c): c is StepState => known.includes(c))
  if (checks.length === n) return checks
  return Array.from({ length: n }, () => (trace.held ? 'held' : 'unknown'))
}

/**
 * How far a trace has been played: the step reached, from the agent's call
 * (0) to the outcome (last); -1 with nothing to play. Each new run plays it
 * again, one step at a time, or all at once with reduced motion.
 */
function usePlayback(run: number, last: number, on: boolean) {
  const [at, setAt] = useState(-1)
  useEffect(() => {
    if (!on) {
      setAt(-1)
      return
    }
    if (reducedMotion()) {
      setAt(last)
      return
    }
    setAt(0)
    const t = setInterval(() => {
      setAt((n) => {
        if (n + 1 >= last) clearInterval(t)
        return Math.min(n + 1, last)
      })
    }, 550)
    return () => clearInterval(t)
  }, [run, last, on])
  return at
}

const STATE_WORDS: Record<StepState, string> = { held: 'holds', failed: 'does not hold', skipped: 'not reached', unknown: 'could not be checked on its own' }

/**
 * A rule's checks in turn, left to right: the agent's call, each check (a
 * check that does not hold means the rule does not apply), and what the rule
 * does. With a trace it plays the call through them: checks that held light
 * up, the one that failed takes its "no" branch, and those after it fade.
 */
export function PolicyFlow({
  rule,
  connectorName = (s) => s,
  trace,
  run = 0,
}: {
  rule: PolicyRule
  connectorName?: (slug: string) => string
  trace?: PolicyTrace
  run?: number
}) {
  const checks = rule.conditions ?? []
  const outcome = OUTCOMES[rule.effect]
  const at = usePlayback(run, checks.length + 1, !!trace)
  const states = trace ? statesOf(trace, checks.length) : []
  // A step's state once the playback reached it; the outcome holds when the rule did.
  const stateAt = (i: number): StepState | undefined => {
    if (!trace || at < i) return undefined
    if (i === 0) return 'held'
    if (i <= checks.length) return states[i - 1]
    return trace.held ? 'held' : 'skipped'
  }
  const played = trace && at >= checks.length + 1
  return (
    <div className="pflow-wrap">
      <ol className="pflow" aria-label={`How ${rule.title} decides`} data-traced={trace ? '' : undefined}>
        <li className="pflow-step" data-state={stateAt(0)}>
          <div className="pflow-node start">
            <span className="pflow-ico" aria-hidden="true">
              <Bot size={16} />
            </span>
            <span className="pflow-head">An agent calls a tool</span>
          </div>
        </li>
        {checks.map((c, i) => {
          const v = checkView(c, connectorName)
          const Icon = v.icon
          const st = stateAt(i + 1)
          return (
            <li key={i} className="pflow-step" data-state={st}>
              <span className="pflow-edge" aria-hidden="true">
                {i > 0 && <span className="pflow-yes">yes</span>}
              </span>
              <div className="pflow-node check">
                <span className="pflow-label">
                  <Icon size={13} aria-hidden="true" />
                  {v.label}
                  {st && <span className="sr-only">, {STATE_WORDS[st]}</span>}
                </span>
                <span className="pflow-head">{v.head}</span>
              </div>
              <span className="pflow-no">
                <CornerDownRight size={13} aria-hidden="true" />
                <b>no</b>
                <span className="pflow-not">Not this rule</span>
              </span>
            </li>
          )
        })}
        <li className="pflow-step pflow-outcome" data-state={stateAt(checks.length + 1)}>
          <span className="pflow-edge" aria-hidden="true">
            {checks.length > 0 && <span className="pflow-yes">yes</span>}
          </span>
          <div className={`pflow-node end ${rule.effect}`}>
            <span className="pflow-ico" aria-hidden="true">
              <outcome.icon size={16} />
            </span>
            <span>
              <span className="pflow-head">{outcome.title}</span>
              <span className="pflow-body">{outcome.body}</span>
            </span>
          </div>
        </li>
      </ol>
      <p className="pflow-foot" role="status">
        {played
          ? trace.held
            ? `The call passed every check, so this rule acts: ${outcome.title.toLowerCase()}.`
            : 'The call took a "no" branch, so this rule does not act on it.'
          : checks.length
            ? 'Every check must hold for this rule to act.'
            : 'This rule has no checks: it acts on every call.'}
      </p>
    </div>
  )
}

const KEYWORDS = new Set(['package', 'import', 'if', 'contains', 'not', 'in', 'some', 'every', 'default', 'else', 'with', 'as', 'true', 'false', 'null'])
const TOKEN = /(#[^\n]*)|("(?:[^"\\\n]|\\.)*"|`[^`]*`)|(\b\d+(?:\.\d+)?\b)|([A-Za-z_][A-Za-z0-9_]*)(?=\s*\()|([A-Za-z_][A-Za-z0-9_]*)/g

/** Rego, coloured: comments, strings, numbers, keywords, calls, and input and data. */
export function highlightRego(src: string): ReactNode[] {
  const out: ReactNode[] = []
  let last = 0
  for (const m of src.matchAll(TOKEN)) {
    const i = m.index ?? 0
    if (i > last) out.push(src.slice(last, i))
    const [all, comment, str, num, call, word] = m
    const cls = comment
      ? 'rg-comment'
      : str
        ? 'rg-string'
        : num
          ? 'rg-constant'
          : call
            ? 'rg-function'
            : KEYWORDS.has(word)
              ? 'rg-keyword'
              : word === 'input' || word === 'data'
                ? 'rg-constant'
                : ''
    out.push(cls ? (
      <span key={i} className={cls}>
        {all}
      </span>
    ) : (
      all
    ))
    last = i + all.length
  }
  if (last < src.length) out.push(src.slice(last))
  return out
}

/** A rule's file, coloured, with a copy button. */
export function RegoSource({ source, label }: { source: string; label: string }) {
  return (
    <div className="prego">
      <CopyButton label="Copy the Rego" text={() => source} className="prego-copy" />
      <pre className="policy-src" tabIndex={0} aria-label={label}>
        <code>{highlightRego(source)}</code>
      </pre>
    </div>
  )
}
