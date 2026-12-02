// The open conversation: its messages and the reply streaming in. Its own
// chunk, loaded when the composer first gets focus. useChat lives here, and
// this view stays mounted through Home's transition, so the stream is never
// owned by something that unmounts.
import { useChat } from '@ai-sdk/react'
import { useQuery } from '@tanstack/react-query'
import { DefaultChatTransport, type DynamicToolUIPart, type UIMessage } from 'ai'
import { useEffect, useMemo, useRef, useState } from 'react'
import { ExternalLink } from 'lucide-react'
import { Link } from 'react-router'
import type { LinkSafetyConfig, LinkSafetyModalProps } from 'streamdown'
import { getChatConversation, stopChatReply } from '../../api'
import { Conversation, ConversationContent, ConversationScrollButton } from '@/components/ai-elements/conversation'
import { Message, MessageContent, MessageResponse } from '@/components/ai-elements/message'
import { Reasoning, ReasoningContent, ReasoningTrigger } from '@/components/ai-elements/reasoning'
import { Tool, ToolContent, ToolHeader, ToolInput, ToolOutput } from '@/components/ai-elements/tool'
import { TooltipProvider } from '@/components/ui/tooltip'
import { Banner } from '../../components/Banner'
import { Card } from '../../components/Card'
import { Confirm } from '../../components/Confirm'
import { ApiError, problemText } from '../../lib/http'
import { useMe } from '../../lib/queries'
import { StartSteps } from '../apps/AppDetail'
import { tapasCode } from './highlight'
import { useChatApp } from './queries'
import { setChatTitle, titleOf } from './shell'

/** What the composer, which Home owns, needs from the conversation. */
export interface ChatControls {
  /** A reply is streaming, or the chat app is starting for the first message. */
  busy: boolean
  /** A reply streams: the composer's button stops it. */
  streaming: boolean
  send: (text: string) => void
  stop: () => void
}

interface Props {
  id: string
  /** The first message, when Home just started this conversation; absent when it is reloaded. */
  first?: string
  onControls: (c: ChatControls) => void
}

const HEADERS = { 'X-Javo-Request': '1' }

/** The text of a message's text parts. */
function textOf(m: UIMessage | undefined): string {
  return (m?.parts ?? []).flatMap((p) => (p.type === 'text' ? [p.text] : [])).join('')
}

/** The words a failed send or load shows: the gateway's problem title when it sent one. */
function errorWords(err: Error): string {
  try {
    const body = JSON.parse(err.message) as { title?: string; detail?: string }
    return body.detail || body.title || err.message
  } catch {
    return err.message || 'Something went wrong. Try again.'
  }
}

/**
 * Whether a link in a reply goes to Tapas itself, such as an app pi just
 * started. Those open at once, in a new tab; any other address asks first.
 * An app's address (/u/<owner>/...) counts only when it is the person's own
 * app: another person's app on this host runs with the viewer's session.
 */
export function ownAddress(href: string, me: string | undefined): boolean {
  let url: URL
  try {
    url = new URL(href, window.location.href)
  } catch {
    return false
  }
  if (url.origin !== window.location.origin) return false
  if (!url.pathname.startsWith('/u/')) return true
  const owner = url.pathname.split('/')[2]
  try {
    return me !== undefined && decodeURIComponent(owner) === me
  } catch {
    return false
  }
}

/** Any other address asks first, in the app's own confirmation, which names where it goes. */
function LinkConfirm({ isOpen, url, onConfirm, onClose }: LinkSafetyModalProps) {
  if (!isOpen) return null
  return (
    <Confirm
      title="Open this link?"
      body="Pi wrote this link. Check where it goes before you open it in a new tab."
      details={<code className="break-all">{url}</code>}
      confirm="Open link"
      icon={ExternalLink}
      busy={false}
      onConfirm={() => {
        onConfirm()
        onClose()
      }}
      onCancel={onClose}
    />
  )
}

/** How links in replies and reasoning open, for the signed-in person. */
function useLinks(): LinkSafetyConfig {
  const me = useMe().data?.id
  return useMemo(() => ({ enabled: true, onLinkCheck: (href: string) => ownAddress(href, me), renderModal: (p: LinkSafetyModalProps) => <LinkConfirm {...p} /> }), [me])
}

/** A tool call's result as pi gave it to the model: its text blocks, else the whole value. */
function outputOf(p: DynamicToolUIPart): unknown {
  if (p.state !== 'output-available') return undefined
  const content = (p.output as { content?: { type?: string; text?: string }[] } | undefined)?.content
  if (Array.isArray(content)) {
    const text = content.flatMap((c) => (c.type === 'text' && c.text ? [c.text] : [])).join('\n')
    if (text) return text
  }
  return p.output
}

function Parts({ message, streaming, links }: { message: UIMessage; streaming: boolean; links: LinkSafetyConfig }) {
  return (
    <>
      {message.parts.map((p, i) => {
        const key = `${message.id}-${i}`
        switch (p.type) {
          case 'text':
            return message.role === 'user' ? (
              <p key={key} className="whitespace-pre-wrap">
                {p.text}
              </p>
            ) : (
              <MessageResponse key={key} plugins={{ code: tapasCode }} linkSafety={links}>
                {p.text}
              </MessageResponse>
            )
          case 'reasoning':
            return (
              <Reasoning key={key} isStreaming={streaming && p.state === 'streaming'} defaultOpen={false}>
                <ReasoningTrigger />
                <ReasoningContent linkSafety={links}>{p.text}</ReasoningContent>
              </Reasoning>
            )
          case 'dynamic-tool':
            return (
              <Tool key={key}>
                <ToolHeader type={`tool-${p.toolName}`} title={p.toolName} state={p.state} />
                <ToolContent>
                  <ToolInput input={p.input} />
                  <ToolOutput output={outputOf(p)} errorText={p.state === 'output-error' ? p.errorText : undefined} />
                </ToolContent>
              </Tool>
            )
          default:
            // step-start, and any part the chat does not draw yet.
            return null
        }
      })}
    </>
  )
}

export default function ChatSession({ id, first, onControls }: Props) {
  const fresh = first !== undefined
  const app = useChatApp()
  const ready = app.state.phase === 'ready'
  const transport = useMemo(
    () =>
      new DefaultChatTransport<UIMessage>({
        api: `/api/chat/conversations/${id}/messages`,
        headers: HEADERS,
        // Pi keeps the conversation: only the new message is sent.
        prepareSendMessagesRequest: ({ messages }) => ({ body: { text: textOf(messages.at(-1)) } }),
      }),
    [id],
  )
  const chat = useChat({ id, transport })
  const links = useLinks()
  const { messages, setMessages, sendMessage, status, error } = chat
  // The last reply announced to screen readers (see below).
  const announced = useRef<string>(undefined)

  // The chat app is made ready on the first message, or to load a
  // conversation after a reload. A reload never creates the app: with none,
  // the conversation cannot exist.
  const asked = useRef(false)
  useEffect(() => {
    if (asked.current) return
    asked.current = true
    void app.ensure({ create: fresh })
  }, [app, fresh])

  const history = useQuery({
    queryKey: ['chat', 'conversation', id],
    enabled: !fresh && ready,
    retry: false,
    staleTime: Infinity,
    queryFn: async () => (await getChatConversation({ path: { id }, throwOnError: true })).data,
  })
  const [loaded, setLoaded] = useState(fresh)
  useEffect(() => {
    if (!history.data || loaded) return
    const old = history.data.messages as UIMessage[]
    announced.current = [...old].reverse().find((m) => m.role === 'assistant')?.id
    setMessages(old)
    setLoaded(true)
  }, [history.data, loaded, setMessages])

  // Messages wait here until the app runs and the history is in, then go
  // one at a time, each after the reply before it. The first message starts
  // here; one sent after a failed start waits behind it, and both go.
  const [pending, setPending] = useState<string[]>(first === undefined ? [] : [first])
  const sending = useRef(false)
  const [done, setDone] = useState(0)
  useEffect(() => {
    if (pending.length === 0 || !ready || !loaded || sending.current) return
    const [next, ...rest] = pending
    sending.current = true
    setPending(rest)
    void sendMessage({ text: next }).finally(() => {
      sending.current = false
      setDone((n) => n + 1)
    })
  }, [pending, ready, loaded, sendMessage, done])

  const failed = app.state.phase === 'failed'
  const streaming = status === 'submitted' || status === 'streaming'
  const busy = streaming || (!failed && (pending.length > 0 || !loaded)) || (!fresh && history.isError)

  const controls = useRef<ChatControls>(null!)
  controls.current = {
    busy,
    streaming,
    send: (text) => {
      setPending((p) => [...p, text])
      // The app may have stopped since the last message: it is started again first.
      void app.ensure({ create: fresh })
    },
    stop: () => {
      // Pi stops, and the stream ends with its finish.
      void stopChatReply({ path: { id } })
    },
  }
  useEffect(() => {
    onControls({ ...controls.current })
  }, [busy, streaming, failed, onControls])

  // The header shows the conversation's title.
  const firstText = first ?? textOf(messages.find((m) => m.role === 'user'))
  useEffect(() => {
    setChatTitle(titleOf(firstText))
  }, [firstText])
  useEffect(() => () => setChatTitle(''), [])

  // Announce each finished reply to screen readers once, not every token.
  // Replies loaded from history are not announced.
  const [said, setSaid] = useState('')
  const lastReply = [...messages].reverse().find((m) => m.role === 'assistant')
  useEffect(() => {
    if (streaming || !lastReply || lastReply.id === announced.current) return
    announced.current = lastReply.id
    const text = textOf(lastReply)
    setSaid(text ? `pi replied: ${text.slice(0, 300)}` : 'pi replied.')
  }, [streaming, lastReply])

  // Waiting messages are shown as they will be.
  const shown: UIMessage[] = [...messages, ...pending.map((text, i): UIMessage => ({ id: `pending-${i}`, role: 'user', parts: [{ type: 'text', text }] }))]
  const last = shown.at(-1)
  const missing = history.error instanceof ApiError && history.error.status === 404

  return (
    <TooltipProvider>
      <Conversation className="chat-log" aria-label="Conversation" aria-live="off">
        <ConversationContent className="chat-column">
          {shown
            .filter((m) => m.role === 'user' || m.role === 'assistant')
            .map((m) => (
              <Message key={m.id} from={m.role as 'user' | 'assistant'}>
                <MessageContent>
                  <Parts message={m} streaming={streaming && m === last} links={links} />
                </MessageContent>
              </Message>
            ))}
          {app.state.phase === 'starting' && (
            <Card className="chat-start" role="status">
              <p className="muted small">Starting your chat app. This takes a minute the first time.</p>
              {app.state.ws && <StartSteps ws={app.state.ws} />}
            </Card>
          )}
          {app.state.phase === 'failed' && (
            <Banner tone="err" title={app.state.message}>
              {app.state.ws ? <Link to={`/apps/${encodeURIComponent(app.state.ws.name)}`}>Open your chat app</Link> : <Link to="/">Start a new chat</Link>}
            </Banner>
          )}
          {missing && (
            <Banner tone="err" title="There is no such conversation.">
              <Link to="/">Start a new chat</Link>
            </Banner>
          )}
          {history.isError && !missing && <Banner tone="err" title={problemText(history.error)} />}
          {error && <Banner tone="err" title={errorWords(error)} />}
        </ConversationContent>
        <ConversationScrollButton aria-label="Scroll to the latest message" />
      </Conversation>
      <p className="sr-only" aria-live="polite">
        {said}
      </p>
    </TooltipProvider>
  )
}
