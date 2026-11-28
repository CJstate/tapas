// Spike only (issue #26): canned data, no backend. Shows whether AI Elements
// and Streamdown render under the gateway's page policy.
import { useEffect, useState } from 'react'
import { Conversation, ConversationContent, ConversationScrollButton } from '@/components/ai-elements/conversation'
import { Message, MessageContent, MessageResponse } from '@/components/ai-elements/message'
import { PromptInput, PromptInputBody, PromptInputFooter, PromptInputSubmit, PromptInputTextarea } from '@/components/ai-elements/prompt-input'
import { Reasoning, ReasoningContent, ReasoningTrigger } from '@/components/ai-elements/reasoning'
import { Tool, ToolContent, ToolHeader, ToolInput, ToolOutput } from '@/components/ai-elements/tool'
import { TooltipProvider } from '@/components/ui/tooltip'
import { tapasCode } from './highlight'
import '../../styles/tailwind.css'

const REPLY = `Here is the app. It reads the CSV and draws one chart.

## What I changed

- Added \`app.py\` with a **Streamlit** page
- Pinned \`pandas\` in the environment

\`\`\`python
import pandas as pd
import streamlit as st

df = pd.read_csv("sales.csv")
st.line_chart(df, x="month", y="revenue")
\`\`\`

| File | Lines |
| --- | --- |
| app.py | 5 |
| pixi.toml | 2 |

Open it from the [apps page](/apps). Inline math: $e^{i\\pi} + 1 = 0$.
`

export function ChatSpike() {
  const [shown, setShown] = useState(0)
  const [sent, setSent] = useState<string[]>([])
  useEffect(() => {
    const t = setInterval(() => setShown((n) => (n >= REPLY.length ? n : n + 6)), 30)
    return () => clearInterval(t)
  }, [])
  const streaming = shown < REPLY.length
  return (
    <TooltipProvider>
      <div className="mx-auto flex h-screen max-w-3xl flex-col p-4" data-testid="chat-spike">
        <Conversation className="flex-1">
          <ConversationContent>
            <Message from="user">
              <MessageContent>Build a Streamlit app that charts sales.csv by month.</MessageContent>
            </Message>
            <Message from="assistant">
              <MessageContent>
                <Reasoning isStreaming={shown < 200} defaultOpen>
                  <ReasoningTrigger />
                  <ReasoningContent>The file has month and revenue columns. A line chart fits.</ReasoningContent>
                </Reasoning>
                <Tool defaultOpen>
                  <ToolHeader type="tool-write" state="output-available" />
                  <ToolContent>
                    <ToolInput input={{ path: 'app.py', bytes: 142 }} />
                    <ToolOutput output="Wrote app.py" errorText={undefined} />
                  </ToolContent>
                </Tool>
                <MessageResponse plugins={{ code: tapasCode }}>{REPLY.slice(0, shown)}</MessageResponse>
              </MessageContent>
            </Message>
            {sent.map((s, i) => (
              <Message from="user" key={i}>
                <MessageContent>{s}</MessageContent>
              </Message>
            ))}
          </ConversationContent>
          <ConversationScrollButton />
        </Conversation>
        <PromptInput onSubmit={(m) => setSent((a) => [...a, m.text ?? ''])}>
          <PromptInputBody>
            <PromptInputTextarea placeholder="Ask pi to build something" />
          </PromptInputBody>
          <PromptInputFooter>
            <span />
            <PromptInputSubmit status={streaming ? 'streaming' : 'ready'} />
          </PromptInputFooter>
        </PromptInput>
      </div>
    </TooltipProvider>
  )
}
