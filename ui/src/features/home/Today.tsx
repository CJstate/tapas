// Home's "Today": the week strip, the day's workflow runs and, beside them,
// the chosen run's detail, with its workflow and a chat about it. Meetings join the list once
// the gateway serves calendar events.
import { ArrowRight, Zap } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { useChatStatus } from '../chat/queries'
import { chatWithPrompt } from '../chat/shell'
import { cronText, duration, outcomeLabel } from '../jobs/format'
import { useJobs } from '../jobs/queries'
import { dayItems, firstSelected, STATUS_LABEL, weekDays, type DayItem } from './day'

const clock = (d: Date) => d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })

function WeekStrip({ now }: { now: Date }) {
  return (
    <ol className="today-week" aria-label="This week">
      {weekDays(now).map((d) => {
        const today = d.toDateString() === now.toDateString()
        return (
          <li key={d.toISOString()} className={today ? 'on' : undefined} aria-current={today ? 'date' : undefined}>
            <span className="today-week-day" aria-hidden="true">
              {d.toLocaleDateString(undefined, { weekday: 'narrow' })}
            </span>
            <span className="today-week-num" aria-hidden="true">
              {d.getDate()}
            </span>
            <span className="sr-only">{d.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' })}</span>
          </li>
        )
      })}
    </ol>
  )
}

function DayRow({ item, selected, onSelect }: { item: DayItem; selected: boolean; onSelect: () => void }) {
  return (
    <li>
      <button type="button" className={`today-row${selected ? ' on' : ''}`} aria-pressed={selected} onClick={onSelect}>
        <span className="today-row-time">{clock(item.at)}</span>
        <span className="today-row-main">
          <span className="today-row-title">{item.job.displayName || item.job.name}</span>
          <span className="today-row-meta">
            <Zap size={14} strokeWidth={1.6} aria-hidden="true" />
            Scheduled workflow
          </span>
        </span>
        <span className={`today-row-status s-${item.status}`}>{STATUS_LABEL[item.status]}</span>
      </button>
    </li>
  )
}

/** What the run did, or when it will: in words, from what the job list carries. */
function about(item: DayItem): string {
  const { job, run } = item
  const schedule = job.schedule ? `Runs ${cronText(job.schedule.cron).replace(/^At/, 'at')}.` : ''
  if (!run) return [`Starts at ${clock(item.at)}.`, schedule].filter(Boolean).join(' ')
  if (item.status === 'running') return [`Running since ${clock(item.at)}.`, schedule].filter(Boolean).join(' ')
  const took = duration(run)
  const outputs = run.outputs?.length ?? 0
  return [
    item.status === 'failed'
      ? `${outcomeLabel(run.outcome)} at ${clock(item.at)}.`
      : `Finished${took ? ` in ${took}` : ''}, started ${clock(item.at)}.`,
    run.message ?? (item.status === 'failed' ? job.problem?.title : undefined),
    outputs > 0 ? `${outputs === 1 ? '1 result file' : `${outputs} result files`} ready.` : undefined,
    schedule,
  ]
    .filter(Boolean)
    .join(' ')
}

/** The chat button's words: get ready for a run to come, a summary of one that ran, help with one that failed. */
function askLabel(item: DayItem): string {
  if (!item.run) return 'Prep me'
  return item.status === 'failed' ? 'Help me fix it' : 'Summarize'
}

/** What the chat is asked about the run. */
function prompt(item: DayItem): string {
  const name = item.job.displayName || item.job.name
  if (!item.run) return `Help me get ready for my "${name}" workflow, which runs at ${clock(item.at)} today. What will it do, and is there anything I should check first?`
  if (item.status === 'failed') return `My "${name}" workflow failed today. Look at its latest run and tell me what went wrong and how to fix it.`
  return `Summarize today's run of my "${name}" workflow: what it did and what it produced.`
}

function Detail({ item, chat }: { item: DayItem; chat: boolean }) {
  const name = item.job.displayName || item.job.name
  const to = `/jobs/${encodeURIComponent(item.job.name)}`
  return (
    <div className="today-detail" aria-live="polite">
      <h3 className="today-detail-h">
        {name} · {clock(item.at)}
      </h3>
      <p className="today-detail-body">{about(item)}</p>
      <div className="today-detail-actions">
        {chat ? (
          <>
            <Link className="btn ghost" to={to}>
              Open workflow
            </Link>
            <Link className="btn primary" to={chatWithPrompt(prompt(item))}>
              {askLabel(item)}
              <ArrowRight size={16} aria-hidden="true" />
            </Link>
          </>
        ) : (
          <Link className="btn primary" to={to}>
            Open workflow
            <ArrowRight size={16} aria-hidden="true" />
          </Link>
        )}
      </div>
    </div>
  )
}

export function Today({ now }: { now: Date }) {
  const jobs = useJobs()
  const chat = useChatStatus().data?.enabled === true
  const items = dayItems(jobs.data ?? [], now)
  const [chosen, setChosen] = useState<string>()
  const selected = items.find((i) => i.key === chosen) ?? firstSelected(items)
  // A list that cannot load says nothing here: the Workflows page says why.
  if (jobs.isError && !jobs.data) return null
  return (
    <section className="today" aria-labelledby="today-h">
      <div className="today-head">
        <div className="today-title">
          <h2 id="today-h" className="today-h">
            Today
          </h2>
          <time className="today-date" dateTime={now.toISOString().slice(0, 10)}>
            {now.toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' })}
          </time>
        </div>
        <WeekStrip now={now} />
      </div>
      {!jobs.data ? (
        <div className="today-body" aria-busy="true" />
      ) : items.length === 0 ? (
        <p className="today-empty">
          No workflows run today. <Link to="/jobs">See your workflows</Link>.
        </p>
      ) : (
        <div className="today-body">
          <ul className="today-list" aria-label="Today's runs">
            {items.map((i) => (
              <DayRow key={i.key} item={i} selected={i.key === selected?.key} onSelect={() => setChosen(i.key)} />
            ))}
          </ul>
          {selected && <Detail item={selected} chat={chat} />}
        </div>
      )}
    </section>
  )
}
