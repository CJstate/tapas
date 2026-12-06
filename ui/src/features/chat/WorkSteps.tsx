import type { DynamicToolUIPart, ReasoningUIPart } from 'ai'
import { useState } from 'react'
import { type LinkSafetyConfig, Streamdown } from 'streamdown'
import { Step, StepContent, StepHeader, StepLive } from '@/components/ai-elements/step'
import { Work, WorkContent, WorkHeader } from '@/components/ai-elements/work'
import { STATE_SAID, THINKING_CAPTION, WORKING, thinkingTitle, thinkingTopic, workSummary } from './steps'
import { ToolStep } from './ToolCall'

/** A part of a reply that is work behind it: pi's reasoning, or a tool call. */
export type StepPart = ReasoningUIPart | DynamicToolUIPart

export function isStep(p: { type: string }): p is StepPart {
  return p.type === 'reasoning' || p.type === 'dynamic-tool'
}

/** Pi's reasoning as one line of the steps: open, it streams in the live box, then reads as text. */
function ThinkingStep({ part, streaming, links }: { part: ReasoningUIPart; streaming: boolean; links: LinkSafetyConfig }) {
  const [picked, setPicked] = useState<boolean>()
  const running = streaming && part.state === 'streaming'
  return (
    <Step open={picked ?? running} onOpenChange={setPicked}>
      <StepHeader title={thinkingTitle(running)} running={running} said={STATE_SAID[running ? 'running' : 'done']} />
      <StepContent>
        {running ? (
          <StepLive title={thinkingTopic(part.text) ?? thinkingTitle(true)} caption={THINKING_CAPTION} text={part.text.replace(/\*\*/g, '')} />
        ) : (
          <div className="work-step-thought">
            <Streamdown linkSafety={links}>{part.text}</Streamdown>
          </div>
        )}
      </StepContent>
    </Step>
  )
}

/**
 * All of a reply's reasoning and tool calls in one block, under one header.
 * While the reply is written the block is open: each step is one line, and
 * the step running now shows what pi writes in the live box. Once the reply
 * is done the block closes to its header, which says what was done; a reply
 * loaded from history is the same, closed. Approval cards and policy notices
 * are not in here: the reply shows them at its end (ToolNotice).
 */
export function WorkSteps({ id, parts, streaming, links }: { id: string; parts: StepPart[]; streaming: boolean; links: LinkSafetyConfig }) {
  const [picked, setPicked] = useState<boolean>()
  return (
    <Work open={picked ?? streaming} onOpenChange={setPicked}>
      <WorkHeader working={streaming} workingText={WORKING} summary={workSummary(parts.map((p) => (p.type === 'reasoning' ? undefined : p.toolName)))} />
      <WorkContent>
        {parts.map((p, i) =>
          p.type === 'reasoning' ? (
            <ThinkingStep key={`${id}-${i}`} part={p} streaming={streaming} links={links} />
          ) : (
            <ToolStep key={p.toolCallId} part={p} streaming={streaming} />
          ),
        )}
      </WorkContent>
    </Work>
  )
}
