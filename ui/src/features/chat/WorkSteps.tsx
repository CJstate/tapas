import type { DynamicToolUIPart, ReasoningUIPart } from 'ai'
import { useState } from 'react'
import { type LinkSafetyConfig, Streamdown } from 'streamdown'
import { Step, StepContent, StepHeader, StepLive } from '@/components/ai-elements/step'
import { Work, WorkContent, WorkHeader } from '@/components/ai-elements/work'
import { type GroupKind, STATE_SAID, WORKING, groupKind, thinkingTitle, thinkingTopic, workSummary } from './steps'
import { StepGroup, ToolStep } from './ToolCall'

/** A part of a reply that is work behind it: pi's reasoning, or a tool call. */
export type StepPart = ReasoningUIPart | DynamicToolUIPart

export function isStep(p: { type: string }): p is StepPart {
  return p.type === 'reasoning' || p.type === 'dynamic-tool'
}

/** Pi's reasoning as a step: the live box while pi thinks, then one line that opens to the text. */
function ThinkingStep({ part, streaming, links }: { part: ReasoningUIPart; streaming: boolean; links: LinkSafetyConfig }) {
  const [picked, setPicked] = useState<boolean>()
  const running = streaming && part.state === 'streaming'
  if (running) {
    // The topic as the title when pi names one, over "Thinking"; else "Thinking" alone.
    const topic = thinkingTopic(part.text)
    return <StepLive title={topic ?? thinkingTitle(true)} caption={topic && thinkingTitle(true)} said={STATE_SAID.running} text={part.text.replace(/\*\*/g, '')} />
  }
  return (
    <Step open={picked ?? false} onOpenChange={setPicked}>
      <StepHeader title={thinkingTitle(false)} said={STATE_SAID.done} />
      <StepContent>
        <div className="work-step-thought">
          <Streamdown linkSafety={links}>{part.text}</Streamdown>
        </div>
      </StepContent>
    </Step>
  )
}

/** A reply's steps as its block draws them: one at a time, or several of one kind in a row as a group. */
type Row = { key: string; part: StepPart } | { key: string; kind: GroupKind; parts: DynamicToolUIPart[] }

/** Folds steps of one kind that follow each other into a group. One alone keeps its own line. */
export function rowsOf(id: string, parts: StepPart[]): Row[] {
  const rows: Row[] = []
  let run: { kind: GroupKind; parts: DynamicToolUIPart[] } | undefined
  const close = () => {
    if (!run) return
    const [first] = run.parts
    rows.push(run.parts.length > 1 ? { key: `group-${first.toolCallId}`, ...run } : { key: first.toolCallId, part: first })
    run = undefined
  }
  parts.forEach((p, i) => {
    const kind = p.type === 'dynamic-tool' ? groupKind(p.toolName) : undefined
    if (p.type === 'dynamic-tool' && kind) {
      if (run?.kind !== kind) close()
      run ??= { kind, parts: [] }
      run.parts.push(p)
      return
    }
    close()
    rows.push({ key: p.type === 'reasoning' ? `${id}-${i}` : p.toolCallId, part: p })
  })
  close()
  return rows
}

/**
 * All of a reply's reasoning and tool calls in one block, under one header.
 * While the reply is written the block is open: each finished step is one
 * line, and the step running now is the live box, with what pi writes. Steps of one
 * kind in a row are one line ("Wrote 3 files"). Once the reply is done the
 * block closes to its header, which says what was done; a reply loaded from
 * history is the same, closed. Approval cards and policy notices are not in
 * here: the reply shows them at its end (ToolNotice).
 */
export function WorkSteps({ id, parts, streaming, links }: { id: string; parts: StepPart[]; streaming: boolean; links: LinkSafetyConfig }) {
  const [picked, setPicked] = useState<boolean>()
  return (
    <Work open={picked ?? streaming} onOpenChange={setPicked}>
      <WorkHeader working={streaming} workingText={WORKING} summary={workSummary(parts.map((p) => (p.type === 'reasoning' ? undefined : p.toolName)))} />
      <WorkContent>
        {rowsOf(id, parts).map((row) =>
          'kind' in row ? (
            <StepGroup key={row.key} kind={row.kind} parts={row.parts} streaming={streaming} />
          ) : row.part.type === 'reasoning' ? (
            <ThinkingStep key={row.key} part={row.part} streaming={streaming} links={links} />
          ) : (
            <ToolStep key={row.key} part={row.part} streaming={streaming} />
          ),
        )}
      </WorkContent>
    </Work>
  )
}
