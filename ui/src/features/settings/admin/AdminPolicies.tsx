import { ArrowLeft, Ban, CircleCheck, Hand, PlugZap } from 'lucide-react'
import { useId, useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router'
import type { PolicyDecision, PolicyRule, PolicySet } from '../../../api'
import { Banner } from '../../../components/Banner'
import { Button } from '../../../components/Button'
import { Card } from '../../../components/Card'
import { EmptyState } from '../../../components/EmptyState'
import { PartTitle } from '../../../components/Section'
import { Segmented } from '../../../components/Segmented'
import { Switch } from '../../../components/Switch'
import { problemText } from '../../../lib/http'
import { useConnectorPolicies, useConnectors, useIsAdmin, useTryConnectorPolicy } from './queries'

type Effect = PolicyDecision['effect']

/** What a rule or a decision does to the call, in words. */
export const EFFECT_LABELS: Record<Effect, string> = {
  deny: 'Blocked',
  require_approval: 'Needs approval',
  allow: 'Allowed',
}

/** What happens to the call once a rule applies. */
const EFFECT_OUTCOMES: Record<PolicyRule['effect'], string> = {
  deny: 'The call does not run. The agent is told why.',
  require_approval: 'The call waits as a plan until a person approves it on the Approvals page or in chat.',
}

const policyPath = (id: string) => `/settings/policies/${encodeURIComponent(id)}`

function EffectTag({ effect }: { effect: Effect }) {
  return <span className={`policy-effect ${effect}`}>{EFFECT_LABELS[effect]}</span>
}

/** Says when no rules have loaded, or when a newer version of them did not. */
function LoadState({ set }: { set: PolicySet }) {
  if (!set.revision) {
    return (
      <div className="section-sm">
        <Banner tone="err" title="No rules have loaded, so every connector call is blocked.">
          {set.failed ? <pre className="policy-error">{set.failed.error}</pre> : 'The gateway found no rule files to load.'}
        </Banner>
      </div>
    )
  }
  if (!set.failed) return null
  return (
    <div className="section-sm">
      <Banner tone="warn" title="A newer version of the rules did not load. The rules below still apply.">
        <pre className="policy-error">{set.failed.error}</pre>
      </Banner>
    </div>
  )
}

/**
 * Settings, Policies (platform admins): the rules the gateway checks every
 * connector call against, read from their ConfigMap, and a way to try a
 * call against them.
 */
export function AdminPolicies() {
  const admin = useIsAdmin()
  const q = useConnectorPolicies(admin)
  if (!admin) return null
  if (q.isError) return <Banner tone="err" title={problemText(q.error)} />
  if (!q.data) return <div className="muted">Loading</div>
  const set = q.data
  const rules = set.rules ?? []
  return (
    <section className="section" aria-label="Policies">
      <div className="section-head tok-head">
        <p className="sub tok-intro">
          Every connector call an agent makes is checked against these rules first. A rule can block the call or hold it for a person to approve. They
          are Rego files in the platform's policy ConfigMap: change them there.
        </p>
      </div>
      <LoadState set={set} />
      {rules.length === 0 ? (
        set.revision && (
          <div className="section-sm">
            <EmptyState title="No rules" body="The loaded files have no deny or require_approval rule, so every call is allowed." />
          </div>
        )
      ) : (
        <div className="section-sm card atable-wrap">
          <table className="atable">
            <caption className="sr-only">Policies</caption>
            <thead>
              <tr>
                <th scope="col">Rule</th>
                <th scope="col">Connector</th>
                <th scope="col">Effect</th>
                <th scope="col">File</th>
              </tr>
            </thead>
            <tbody>
              {rules.map((r) => (
                <tr key={r.id}>
                  <td>
                    <Link to={policyPath(r.id)} className="policy-title">
                      {r.title}
                    </Link>
                    <div className="faint small">{r.description}</div>
                  </td>
                  <td>{r.connectors?.length ? <span className="mono">{r.connectors.join(', ')}</span> : <span className="faint">Any</span>}</td>
                  <td>
                    <EffectTag effect={r.effect} />
                  </td>
                  <td className="mono small">
                    {r.file}:{r.line}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {set.revision && (
        <div className="section-sm">
          <TryCall rules={rules} />
        </div>
      )}
      {set.revision && <p className="faint small">Revision {set.revision}</p>}
    </section>
  )
}

/** One rule: its checks as a flow, what it does, and its Rego. */
export function AdminPolicy() {
  const admin = useIsAdmin()
  const { id = '' } = useParams()
  const q = useConnectorPolicies(admin)
  if (!admin) return null
  if (q.isError) return <Banner tone="err" title={problemText(q.error)} />
  if (!q.data) return <div className="muted">Loading</div>
  const rule = q.data.rules?.find((r) => r.id === id)
  const back = (
    <Link to="/settings/policies" className="policy-back">
      <ArrowLeft size={14} aria-hidden="true" /> All policies
    </Link>
  )
  if (!rule) {
    return (
      <section className="section" aria-label="Policy">
        {back}
        <Banner tone="warn" title="This rule is not in the loaded rules any more.">
          Its file may have changed. Find it again in the list.
        </Banner>
      </section>
    )
  }
  const tools = rule.tools ?? []
  return (
    <section className="section policy" aria-labelledby="policy-title">
      {back}
      <div className="policy-head">
        <h2 id="policy-title">{rule.title}</h2>
        <EffectTag effect={rule.effect} />
      </div>
      <p className="sub">{rule.description}</p>
      <dl className="policy-facts">
        <div>
          <dt>Connectors</dt>
          <dd>{rule.connectors?.length ? <span className="mono">{rule.connectors.join(', ')}</span> : 'Any'}</dd>
        </div>
        <div>
          <dt>Tools</dt>
          <dd>{tools.length ? <span className="mono">{tools.join(', ')}</span> : 'Any'}</dd>
        </div>
        <div>
          <dt>File</dt>
          <dd className="mono">
            {rule.file}:{rule.line}
          </dd>
        </div>
        <div>
          <dt>Package</dt>
          <dd className="mono">{rule.package}</dd>
        </div>
      </dl>
      <Card className="pad section-sm">
        <PartTitle part="policies" as="h3" className="card-h">
          How the rule decides
        </PartTitle>
        <Flow rule={rule} />
      </Card>
      <Card className="pad section-sm">
        <PartTitle part="code" as="h3" className="card-h">
          Rego
        </PartTitle>
        <pre className="policy-src" tabIndex={0} aria-label={`Rego of ${rule.title}`}>
          <code>{rule.source}</code>
        </pre>
      </Card>
    </section>
  )
}

/** The rule's checks in turn, from the agent's call to what the rule does. */
export function Flow({ rule }: { rule: PolicyRule }) {
  const checks = rule.conditions ?? []
  const Outcome = rule.effect === 'deny' ? Ban : Hand
  return (
    <ol className="policy-flow" aria-label={`How ${rule.title} decides`}>
      <li className="policy-step start">
        <PlugZap size={16} aria-hidden="true" className="policy-step-ico" />
        <div>
          <div className="policy-step-t">An agent calls a connector tool</div>
        </div>
      </li>
      {checks.map((c, i) => (
        <li key={i} className="policy-step check">
          <span className="policy-step-n" aria-hidden="true">
            {i + 1}
          </span>
          <div>
            <div className="policy-step-t">{c.text || 'A check written in Rego'}</div>
            {c.rego && <code className="policy-step-rego">{c.rego}</code>}
            <div className="policy-step-else faint small">If not, this rule does not apply.</div>
          </div>
        </li>
      ))}
      <li className={`policy-step end ${rule.effect}`}>
        <Outcome size={16} aria-hidden="true" className="policy-step-ico" />
        <div>
          <div className="policy-step-t">{EFFECT_LABELS[rule.effect]}</div>
          <div className="small">{EFFECT_OUTCOMES[rule.effect]}</div>
        </div>
      </li>
    </ol>
  )
}

const MODES = [
  { value: 'read', label: 'Read' },
  { value: 'write', label: 'Write' },
] as const

type Mode = (typeof MODES)[number]['value']

/** Try a call against the loaded rules: the decision, and the rules that made it. Nothing reaches the connector. */
function TryCall({ rules }: { rules: PolicyRule[] }) {
  const admin = useIsAdmin()
  const connectors = useConnectors(admin).data ?? []
  const tryIt = useTryConnectorPolicy()
  const ids = { connector: useId(), connectors: useId(), tool: useId(), tools: useId(), mode: useId(), groups: useId() }
  const [connector, setConnector] = useState('')
  const [tool, setTool] = useState('')
  const [mode, setMode] = useState<Mode>('write')
  const [groups, setGroups] = useState('')
  const [approved, setApproved] = useState(false)
  const known = connectors.find((c) => c.slug === connector)
  // Tools the connector listed, and those the rules name for it.
  const tools = [...new Set([...(known?.tools ?? []).map((t) => t.name), ...rules.filter((r) => r.connectors?.includes(connector)).flatMap((r) => r.tools ?? [])])].sort()
  const slugs = [...new Set([...connectors.map((c) => c.slug), ...rules.flatMap((r) => r.connectors ?? [])])].sort()

  const pickTool = (t: string) => {
    setTool(t)
    const m = known?.toolModes?.[t]
    if (m === 'read' || m === 'write') setMode(m)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!connector.trim() || !tool.trim()) return
    const list = groups
      .split(',')
      .map((g) => g.trim())
      .filter(Boolean)
    tryIt.mutate({ connector: connector.trim(), tool: tool.trim(), mode, groups: list, approved })
  }

  return (
    <Card className="pad">
      <form onSubmit={submit} noValidate aria-describedby={`${ids.connector}-hint`}>
        <PartTitle part="review" as="h3" className="card-h">
          Try a call
        </PartTitle>
        <p className="sub small" id={`${ids.connector}-hint`}>
          See what the loaded rules decide for a call. Nothing is sent to the connector.
        </p>
        <div className="policy-try">
          <div className="field">
            <label htmlFor={ids.connector}>Connector</label>
            <input
              id={ids.connector}
              className="input mono"
              list={ids.connectors}
              value={connector}
              placeholder="gmail"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => setConnector(e.target.value)}
            />
            <datalist id={ids.connectors}>
              {slugs.map((s) => (
                <option key={s} value={s} />
              ))}
            </datalist>
          </div>
          <div className="field">
            <label htmlFor={ids.tool}>Tool</label>
            <input
              id={ids.tool}
              className="input mono"
              list={ids.tools}
              value={tool}
              placeholder="send_email"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => pickTool(e.target.value)}
            />
            <datalist id={ids.tools}>
              {tools.map((t) => (
                <option key={t} value={t} />
              ))}
            </datalist>
          </div>
          <div className="field" role="group" aria-labelledby={ids.mode}>
            <span id={ids.mode} className="field-label">
              Mode
            </span>
            <Segmented label="Tool mode" value={mode} options={[...MODES]} onChange={setMode} />
          </div>
          <div className="field">
            <label htmlFor={ids.groups}>Groups</label>
            <input
              id={ids.groups}
              className="input"
              value={groups}
              placeholder="recruiting, sales"
              autoComplete="off"
              spellCheck={false}
              aria-describedby={`${ids.groups}-hint`}
              onChange={(e) => setGroups(e.target.value)}
            />
            <span className="hint" id={`${ids.groups}-hint`}>
              The groups of the person the call is for, separated by commas.
            </span>
          </div>
        </div>
        <div className="field">
          <Switch label="Already approved: check it as a plan a person approved, about to run" checked={approved} onChange={setApproved} />
        </div>
        <div className="row tok-form-act">
          <Button type="submit" variant="primary" disabled={!connector.trim() || !tool.trim() || tryIt.isPending}>
            Check the call
          </Button>
        </div>
      </form>
      {tryIt.isError && <Banner tone="err" title={problemText(tryIt.error)} />}
      {tryIt.data && <TryResult d={tryIt.data} />}
    </Card>
  )
}

function TryResult({ d }: { d: PolicyDecision }) {
  const rules = d.rules ?? []
  const Icon = d.effect === 'allow' ? CircleCheck : d.effect === 'deny' ? Ban : Hand
  return (
    <div className={`policy-result ${d.effect}`} role="status" aria-label="What the rules decide">
      <Icon size={18} aria-hidden="true" className="policy-step-ico" />
      <div>
        <div className="policy-step-t">{EFFECT_LABELS[d.effect]}</div>
        {d.effect === 'allow' && <div className="small">No rule applies, so the call goes ahead.</div>}
        {d.reason && d.effect !== 'allow' && <div className="small">{d.reason}</div>}
        {rules.length > 0 && (
          <ul className="policy-result-rules small">
            {rules.map((r, i) => (
              <li key={`${r.id}-${i}`}>{r.id ? <Link to={policyPath(r.id)}>{r.title}</Link> : r.title}</li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}
