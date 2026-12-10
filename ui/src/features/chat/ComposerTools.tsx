// The controls along the foot of the chat's composer: files from the home
// folder, the person's connected accounts, what pi remembers about them, the
// model pi answers with, and voice input. The chat API takes text only, so a file goes as its path, which pi
// can open: it works in the same home folder.
import { Brain, ChevronDown, FileText, Mic, Plug, Plus, X } from 'lucide-react'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Link } from 'react-router'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { usePromptInputController } from '@/components/ai-elements/prompt-input'
import { useMemories, useMyConnectors } from '../../lib/queries'
import { ConnectorLogo } from '../../components/KindLogo'
import { useAgentStatus } from '../ai/ai'
import { setChatConnector, useConnectorsOff } from './connectors'
import { pickChatModel, useChatModel } from './model'

// The file picker and its tree load the first time + is used.
const HomePicker = lazy(() => import('../files/HomePicker').then((m) => ({ default: m.HomePicker })))

/** The message with the chosen files listed after it, by their place in the home folder. */
export function withFiles(text: string, files: string[]): string {
  if (files.length === 0) return text
  return `${text}\n\nFiles in my home folder:\n${files.map((f) => `- ${f}`).join('\n')}`
}

/** + : choose a file of the home folder to send with the message. */
export function AttachButton({ onAdd }: { onAdd: (path: string) => void }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" className="composer-icon" aria-label="Add a file from your home folder" title="Add a file" onClick={() => setOpen(true)}>
        <Plus size={16} aria-hidden="true" />
      </button>
      {/* On the page's body: inside the composer its overlay would sit under the sidebar. */}
      {open &&
        createPortal(
          <Suspense fallback={null}>
            <HomePicker
              extensions={[]}
              acceptReason="Any file of your home folder"
              onChoose={(p) => {
                onAdd(p)
                setOpen(false)
              }}
              onClose={() => setOpen(false)}
            />
          </Suspense>,
          document.body,
        )}
    </>
  )
}

/** The files going with the next message, each with a button to take it back. */
export function Attachments({ files, onRemove }: { files: string[]; onRemove: (path: string) => void }) {
  if (files.length === 0) return null
  return (
    <ul className="composer-files" aria-label="Files to send">
      {files.map((f) => {
        const name = f.split('/').pop() || f
        const folder = f.includes('/') ? f.slice(0, f.lastIndexOf('/')) : 'Home folder'
        return (
          <li key={f} className="composer-file">
            <span className="composer-file-icon" aria-hidden="true">
              <FileText size={16} />
            </span>
            <span className="composer-file-text">
              <span className="composer-file-name" title={f}>
                {name}
              </span>
              <span className="composer-file-meta">{folder}</span>
            </span>
            <button type="button" className="composer-file-remove" aria-label={`Remove ${name}`} onClick={() => onRemove(f)}>
              <X size={14} aria-hidden="true" />
            </button>
          </li>
        )
      })}
    </ul>
  )
}

/**
 * Connectors · n: the connected accounts, each with a check while pi may use
 * it in the chat, and where to connect more. Choosing one turns it off or on
 * from the next message (connectors.ts); n counts the ones that are on. An
 * account the vendor no longer accepts is listed off and cannot be chosen
 * until it is connected again: pi has no tools from it.
 */
export function ConnectorsChip() {
  const all = useMyConnectors().data
  const off = useConnectorsOff()
  if (!all || all.length === 0) return null
  const connected = all.filter((c) => c.connected)
  const usable = (c: (typeof connected)[number]) => c.status !== 'needs_reauth'
  const on = connected.filter((c) => usable(c) && !off.includes(c.slug)).length
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<button type="button" className="composer-chip" aria-label={`Connectors: ${on} of ${connected.length} on`} />}>
        <Plug size={12} aria-hidden="true" />
        <span className="composer-chip-label">Connectors · </span>
        {on}
        <ChevronDown size={12} aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="composer-menu composer-connectors">
        <DropdownMenuGroup>
          {connected.length === 0 && <DropdownMenuLabel>Nothing connected yet</DropdownMenuLabel>}
          {connected.map((c) => (
            <DropdownMenuCheckboxItem
              key={c.id}
              className="composer-connector"
              checked={usable(c) && !off.includes(c.slug)}
              disabled={!usable(c)}
              onCheckedChange={(checked) => setChatConnector(c.slug, checked)}
            >
              <ConnectorLogo catalogId={c.catalogId} inline />
              <span className="composer-connector-name">
                {c.name}
                {usable(c) ? '' : ' (connect again)'}
              </span>
            </DropdownMenuCheckboxItem>
          ))}
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem render={<Link to="/settings/connections" />}>Manage connectors</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** What a message starts with to be stored as written (internal/ai/agentproxy). */
export const REMEMBER = 'remember: '

/**
 * Memory · n: how much pi remembers about the person, a way to save something
 * on purpose, and where to see and delete it. It is left out when memory is
 * off on the platform (the list answers 404) and when pi runs on the person's
 * own key, which never reaches the platform's memory.
 */
export function MemoryChip() {
  const { textInput } = usePromptInputController()
  const memories = useMemories()
  const mode = useAgentStatus().data?.mode
  if (mode !== 'platform' || !memories.data) return null
  const n = memories.data.length
  const remember = () => {
    if (!textInput.value.toLowerCase().startsWith(REMEMBER.trim())) textInput.setInput(REMEMBER + textInput.value)
    // After the menu has closed and given focus back to its trigger.
    setTimeout(() => {
      const box = document.querySelector<HTMLTextAreaElement>('.chat-composer textarea')
      box?.focus()
      box?.setSelectionRange(box.value.length, box.value.length)
    })
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<button type="button" className="composer-chip" aria-label={`Memory: ${n} remembered`} />}>
        <Brain size={12} aria-hidden="true" />
        <span className="composer-chip-label">Memory · </span>
        {n}
        <ChevronDown size={12} aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="composer-menu">
        <DropdownMenuGroup>
          <DropdownMenuLabel>{n === 0 ? 'Nothing remembered yet' : `Pi remembers ${n} ${n === 1 ? 'thing' : 'things'} about you`}</DropdownMenuLabel>
          <DropdownMenuItem onClick={remember}>Remember something</DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem render={<Link to="/settings/memories" />}>Manage memories</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** A model's name, with its provider prefix (anthropic/) in a span that a phone leaves out. */
function ModelName({ model }: { model: string }) {
  const cut = model.lastIndexOf('/') + 1
  return (
    <span className="composer-chip-text">
      {cut > 0 && <span className="composer-chip-provider">{model.slice(0, cut)}</span>}
      {model.slice(cut)}
    </span>
  )
}

/**
 * The model pi answers with. Where the admin allows more than one, the person
 * picks here and the next message is answered by the pick (model.ts). With
 * one, or on the person's own key, it only says which model it is.
 */
export function ModelChip() {
  const agent = useAgentStatus().data
  const { choices, model: picked } = useChatModel()
  const model = picked ?? agent?.model
  if (!agent || !model) return null
  if (choices.length > 0) {
    return (
      <DropdownMenu>
        <DropdownMenuTrigger render={<button type="button" className="composer-chip quiet" aria-label={`Model: ${model}`} title={model} />}>
          <ModelName model={model} />
          <ChevronDown size={14} aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="composer-menu">
          <DropdownMenuGroup>
            <DropdownMenuLabel>Answer the next message with</DropdownMenuLabel>
            <DropdownMenuRadioGroup value={model} onValueChange={(m) => pickChatModel(String(m))}>
              {choices.map((m) => (
                <DropdownMenuRadioItem key={m} value={m}>
                  {m}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    )
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<button type="button" className="composer-chip quiet" aria-label={`Model: ${model}`} title={model} />}>
        <ModelName model={model} />
        <ChevronDown size={14} aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="composer-menu">
        <DropdownMenuGroup>
          <DropdownMenuLabel>{agent.mode === 'own' ? 'Your model' : 'The model your admin set up'}</DropdownMenuLabel>
          <DropdownMenuItem disabled>{model}</DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem render={<Link to="/settings/secrets" />}>Change the model in Settings</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

interface Recognition {
  continuous: boolean
  interimResults: boolean
  lang: string
  start(): void
  stop(): void
  onresult: ((e: { resultIndex: number; results: ArrayLike<ArrayLike<{ transcript: string }> & { isFinal: boolean }> }) => void) | null
  onend: (() => void) | null
  onerror: ((e: { error: string }) => void) | null
}

/** What to tell the person when speech recognition stops on an error; nothing for one that needs no word. */
export function voiceProblem(error: string): string | undefined {
  switch (error) {
    case 'not-allowed':
    case 'service-not-allowed':
      return 'The microphone is blocked. Allow it for this site in your browser.'
    case 'audio-capture':
      return 'No microphone was found.'
    case 'network':
      return 'Speech recognition needs a network connection.'
    case 'language-not-supported':
      return 'Speech recognition does not support your language.'
    default:
      // no-speech, aborted: the person stopped, or said nothing.
      return undefined
  }
}

/** The browser's speech recognition, where it has one. */
function recognizer(): (new () => Recognition) | undefined {
  const w = window as unknown as {
    SpeechRecognition?: new () => Recognition
    webkitSpeechRecognition?: new () => Recognition
  }
  return w.SpeechRecognition ?? w.webkitSpeechRecognition
}

/**
 * The mic: speak, and what is heard is added to the message. It uses the
 * browser's own speech recognition, so it shows only where the browser has
 * one; some browsers (Chrome) send the audio to their maker's service. The
 * gateway's Permissions-Policy allows the microphone on its own origin for
 * this. When recognition stops on an error, a line beside it says why.
 */
export function VoiceButton() {
  const { textInput } = usePromptInputController()
  const [listening, setListening] = useState(false)
  const [problem, setProblem] = useState<string>()
  const rec = useRef<Recognition | null>(null)
  // The latest text, for the recognizer's callback.
  const text = useRef(textInput.value)
  text.current = textInput.value
  useEffect(() => () => rec.current?.stop(), [])
  const Recognizer = recognizer()
  if (!Recognizer) return null
  const toggle = () => {
    if (listening) {
      rec.current?.stop()
      return
    }
    const r = new Recognizer()
    r.continuous = true
    r.interimResults = false
    r.lang = navigator.language || 'en-US'
    r.onresult = (e) => {
      let heard = ''
      for (let i = e.resultIndex; i < e.results.length; i++) if (e.results[i].isFinal) heard += e.results[i][0].transcript
      heard = heard.trim()
      if (heard) textInput.setInput(text.current ? `${text.current} ${heard}` : heard)
    }
    r.onend = () => setListening(false)
    r.onerror = (e) => {
      setListening(false)
      setProblem(voiceProblem(e.error))
    }
    rec.current = r
    setProblem(undefined)
    try {
      r.start()
      setListening(true)
    } catch {
      setProblem('Speech recognition could not start.')
    }
  }
  return (
    <>
      {problem && (
        <span className="composer-voice-problem" role="status">
          {problem}
        </span>
      )}
      <button
        type="button"
        className={listening ? 'composer-icon on' : 'composer-icon'}
        aria-label={listening ? 'Stop listening' : 'Speak your message'}
        aria-pressed={listening}
        title={listening ? 'Stop listening' : 'Speak'}
        onClick={toggle}
      >
        <Mic size={16} aria-hidden="true" />
      </button>
    </>
  )
}
