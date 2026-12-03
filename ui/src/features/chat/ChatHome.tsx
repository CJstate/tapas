// The chat with pi. At /chat, with no conversation open, it is a greeting
// and the composer in the middle of the screen; the first message opens
// /chat/{id}, and the composer moves to the bottom as the reply streams in.
// The composer stays mounted through that move, and so does the open
// conversation (ChatSession), which owns the stream. /chat?prompt= fills the
// composer without sending, for Home's starter ideas.
import { Hammer } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  PromptInput,
  PromptInputBody,
  PromptInputButton,
  PromptInputFooter,
  PromptInputProvider,
  PromptInputSubmit,
  PromptInputTextarea,
  usePromptInputController,
} from '@/components/ai-elements/prompt-input'
import { Banner } from '../../components/Banner'
import { BrandLogo } from '../../components/BrandLogo'
import { problemText } from '../../lib/http'
import { useMe } from '../../lib/queries'
import { agentLabel, useAgentStatus, useBuildWithAgent } from '../ai/ai'
import type { ChatControls } from './ChatSession'
import { newConversationId, useChatStatus } from './queries'
import ChatHistory from './ChatHistory'
import { greeting, useChatTitle, withTransition } from './shell'

const loadSession = () => import('./ChatSession')

/** The composer's state while the open conversation's code loads: nothing can be sent yet. */
const LOADING: ChatControls = { busy: true, streaming: false, send: () => {}, stop: () => {} }
const ChatSession = lazy(loadSession)

/** The longest prompt /chat?prompt= puts in the composer. */
const MAX_PREFILL = 4000

interface ComposerProps {
  controls?: ChatControls
  /** Put the cursor in the composer: it holds a prompt to read over and send. */
  focus?: boolean
  onSend: (text: string) => void
  /** In the empty Home's composer, beside Send: build an app with pi in a terminal instead. */
  build?: { label: string; onBuild: (text: string) => void; pending: boolean }
}

function Composer({ controls, focus, onSend, build }: ComposerProps) {
  const { textInput } = usePromptInputController()
  const busy = controls?.busy ?? false
  const empty = textInput.value.trim() === ''
  return (
    <PromptInput className="chat-composer" onSubmit={({ text }) => (text.trim() && !busy ? onSend(text) : undefined)}>
      {/* The text box stays enabled while pi replies, so it keeps focus and the next
          message can be typed; Enter sends nothing until the reply ends. */}
      <PromptInputBody
        onKeyDownCapture={(e) => {
          if (busy && e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault()
            e.stopPropagation()
          }
        }}
      >
        <PromptInputTextarea
          aria-label="Message pi"
          placeholder="Ask pi to build or explain something"
          autoFocus={focus}
          // Load the conversation's code now, so the move to it does not wait on a download.
          onFocus={() => void loadSession()}
        />
      </PromptInputBody>
      <PromptInputFooter>
        {build ? (
          <PromptInputButton
            variant="outline"
            className="text-foreground"
            disabled={empty || build.pending}
            onClick={() => {
              build.onBuild(textInput.value)
              textInput.clear()
            }}
          >
            <Hammer aria-hidden="true" />
            {build.label}
          </PromptInputButton>
        ) : (
          <span />
        )}
        {controls?.streaming ? (
          <PromptInputSubmit status="streaming" type="button" aria-label="Stop the reply" onClick={controls.stop} />
        ) : (
          <PromptInputSubmit status={busy ? 'submitted' : 'ready'} aria-label="Send" disabled={busy || empty} />
        )}
      </PromptInputFooter>
    </PromptInput>
  )
}

export function ChatHome() {
  const status = useChatStatus()
  const agent = useAgentStatus()
  const me = useMe().data
  const { id } = useParams()
  const navigate = useNavigate()
  const buildApp = useBuildWithAgent()
  // A prompt handed over in the address fills the composer once, and leaves
  // the address so a reload or Back does not bring it again.
  const [params, setParams] = useSearchParams()
  const [prefill] = useState(() => (params.get('prompt') ?? '').slice(0, MAX_PREFILL))
  useEffect(() => {
    if (!params.has('prompt')) return
    setParams(
      (p) => {
        p.delete('prompt')
        return p
      },
      { replace: true },
    )
  }, [params, setParams])
  // The first message of the conversation Home just started, sent once its chat app runs.
  const [first, setFirst] = useState<{ id: string; text: string }>()
  const [controls, setControls] = useState<ChatControls>()
  const onControls = useCallback((c: ChatControls) => setControls(c), [])
  // The first message goes once. Once another conversation, or Home, is
  // open it is dropped, so returning to its conversation (Back, or
  // Conversations) loads it rather than sending it again.
  useEffect(() => {
    setFirst((f) => (f?.id === id ? f : undefined))
  }, [id])

  // With no top bar, the open conversation's title names the browser tab.
  const title = useChatTitle()
  useEffect(() => {
    if (!title) return
    const before = document.title
    document.title = `${title} · ${before}`
    return () => {
      document.title = before
    }
  }, [title])

  // Apps when chat is off, or when its status never loaded; a failed refetch keeps what is shown.
  if ((status.isError && !status.data) || status.data?.enabled === false) return <Navigate to="/apps" replace />
  if (!status.data) return null

  const noModel = agent.data?.mode === 'login'
  const pi = agent.data?.available && !noModel ? agentLabel(agent.data.template) : undefined

  const send = (text: string) => {
    if (id) {
      controls?.send(text)
      return
    }
    const next = newConversationId()
    withTransition(() => {
      setControls(undefined)
      setFirst({ id: next, text })
      navigate(`/chat/${next}`)
    })
  }

  const onBuild = (text: string) =>
    buildApp.mutate(text, { onSuccess: (ws) => navigate(`/apps/${encodeURIComponent(ws.name)}`, { state: { building: true } }) })

  const name = me?.displayName?.split(' ')[0]
  return (
    <div className={`chat ${id ? 'chat-open' : 'chat-empty'}`}>
      <div className="chat-tools">
        <ChatHistory />
      </div>
      {id ? (
        <Suspense fallback={<div className="chat-log" />}>
          <ChatSession key={id} id={id} first={first?.id === id ? first.text : undefined} onControls={onControls} />
        </Suspense>
      ) : (
        <div className="chat-intro">
          <div className="chat-mark" aria-hidden="true">
            <BrandLogo />
          </div>
          <h1 className="chat-hello">{name ? `${greeting()}, ${name}` : greeting()}</h1>
        </div>
      )}
      <div className="chat-dock">
        {noModel ? (
          <Banner tone="info" title="Pi needs a model before it can chat.">
            Add your own model key in <Link to="/settings/secrets">Settings</Link>, or ask an admin to set one for everyone.
          </Banner>
        ) : (
          <PromptInputProvider initialInput={id ? '' : prefill}>
            <Composer
              controls={id ? (controls ?? LOADING) : undefined}
              focus={!id && prefill !== ''}
              onSend={send}
              build={!id && pi ? { label: `Build with ${pi}`, onBuild, pending: buildApp.isPending } : undefined}
            />
          </PromptInputProvider>
        )}
        {buildApp.isError && <Banner tone="err" title={problemText(buildApp.error)} />}
      </div>
    </div>
  )
}

export default ChatHome
