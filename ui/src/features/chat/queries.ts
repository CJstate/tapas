import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useState } from 'react'
import { deleteChatConversation, getChatStatus, listChatConversations, startWorkspace, type ChatConversation, type ChatStatus, type Workspace } from '../../api'
import { ApiError, problemText } from '../../lib/http'
import { keys, templatesQuery, useCreateWorkspace, useWorkspace } from '../../lib/queries'

export const chatStatusKey = ['chat', 'status'] as const

const fetchStatus = async (): Promise<ChatStatus> => (await getChatStatus({ throwOnError: true })).data

/** Whether the person may chat, which template their chat app comes from, and that app's state. */
export function useChatStatus() {
  return useQuery({ queryKey: chatStatusKey, queryFn: fetchStatus, staleTime: 30_000 })
}

/** A new conversation's id: the browser picks it, so the address changes before the server answers. */
export function newConversationId(): string {
  return crypto.randomUUID().toLowerCase()
}

/** The display name of the chat app Home creates. */
export const CHAT_APP_NAME = 'pi chat'

export type ChatAppState =
  | { phase: 'idle' }
  /** Asking whether the app runs, before a message goes. */
  | { phase: 'checking' }
  | { phase: 'starting'; ws?: Workspace }
  | { phase: 'ready' }
  | { phase: 'failed'; message: string; ws?: Workspace }

/**
 * The person's chat app, made ready on demand: created when they have none,
 * started when it is stopped, then followed until it runs. Opening Home
 * starts nothing; `ensure` runs on loading a conversation, which needs the
 * app, and before each message, since the app may have stopped since.
 */
export function useChatApp() {
  const qc = useQueryClient()
  const createApp = useCreateWorkspace()
  const [state, setState] = useState<ChatAppState>({ phase: 'idle' })
  const [name, setName] = useState('')
  // useWorkspace polls while the app settles.
  const watched = useWorkspace(name, name !== '').data

  useEffect(() => {
    if (state.phase !== 'starting' || !watched || watched.name !== name) return
    if (watched.phase === 'Running') {
      setState({ phase: 'ready' })
      void qc.invalidateQueries({ queryKey: chatStatusKey })
    } else if (watched.phase === 'Failed') {
      setState({ phase: 'failed', message: 'Your chat app did not start. Open it in Apps to see why.', ws: watched })
    }
  }, [state.phase, watched, name, qc])

  /** Makes the app ready. create false (a reloaded conversation) does not create one: with none, there is no such conversation. */
  const ensure = useCallback(async ({ create }: { create: boolean }) => {
    setState({ phase: 'checking' })
    try {
      const s = await qc.fetchQuery({ queryKey: chatStatusKey, queryFn: fetchStatus, staleTime: 0 })
      if (!s.enabled || !s.template) {
        setState({ phase: 'failed', message: 'Chat is not available to you.' })
        return
      }
      if (s.app?.phase === 'Running') {
        setState({ phase: 'ready' })
        return
      }
      let target = s.app?.name
      if (!target && !create) {
        setState({ phase: 'failed', message: 'There is no such conversation.' })
        return
      }
      // Not followed until the start answers: the app's cached state may still say Running.
      setName('')
      setState({ phase: 'starting' })
      if (target) {
        const ws = (await startWorkspace({ path: { name: target }, throwOnError: true })).data
        qc.setQueryData(keys.workspace(target), ws)
        void qc.invalidateQueries({ queryKey: keys.workspaces, exact: true })
      } else {
        // The template's starter project, when it has one, is the folder pi works in.
        const tpl = (await qc.fetchQuery(templatesQuery)).items?.find((t) => t.name === s.template)
        target = (await createApp.mutateAsync({ displayName: CHAT_APP_NAME, template: s.template, ...(tpl?.sample ? { sample: true } : {}) })).name
      }
      setName(target)
    } catch (err) {
      setState({ phase: 'failed', message: problemText(err) })
    }
  }, [qc, createApp])

  const ws = state.phase === 'starting' && watched?.name === name ? watched : undefined
  return { state: state.phase === 'starting' ? { phase: 'starting' as const, ws } : state, ensure }
}

export const conversationsKey = ['chat', 'conversations'] as const

// Conversations started in this tab that pi has not saved yet: the first
// message waits for the chat app, and pi saves the session as it replies.
// Each is the object put in the cache, so a list read again keeps it first
// until the chat app lists it itself.
const unsaved = new WeakSet<ChatConversation>()

/** List a conversation just started, at once, before pi saves it. */
export function noteStarted(qc: QueryClient, id: string, title: string) {
  const now = new Date().toISOString()
  const c: ChatConversation = { id, title, createdAt: now, updatedAt: now }
  unsaved.add(c)
  qc.setQueryData<ChatConversation[]>(conversationsKey, (list) => [c, ...(list ?? []).filter((x) => x.id !== id)])
}

/** The person's saved conversations, the most recent first. Their chat app must run to list them. */
export function useChatConversations(enabled: boolean) {
  const qc = useQueryClient()
  return useQuery({
    queryKey: conversationsKey,
    enabled,
    retry: false,
    queryFn: async () => {
      const saved = (await listChatConversations({ throwOnError: true })).data.items ?? []
      const ids = new Set(saved.map((c) => c.id))
      const pending = (qc.getQueryData<ChatConversation[]>(conversationsKey) ?? []).filter((c) => unsaved.has(c) && !ids.has(c.id))
      return [...pending, ...saved]
    },
  })
}

/** Delete a conversation for good. It leaves the list at once; pi refuses while it is replying in it. */
export function useDeleteConversation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) => {
      await deleteChatConversation({ path: { id }, throwOnError: true })
    },
    onSuccess: (_, id) => {
      qc.setQueryData<{ id: string }[]>(conversationsKey, (list) => list?.filter((c) => c.id !== id))
      void qc.invalidateQueries({ queryKey: conversationsKey })
    },
  })
}

/** The reasons of the chat problems the UI acts on (the gateway's message codes). */
export const Reason = {
  NotRunning: 'ChatNotRunning',
  NoApp: 'ChatNoApp',
  Busy: 'ChatBusy',
} as const

/**
 * A chat problem's reason, from a failed API call (ApiError) or a failed
 * send in useChat (the AI SDK's error, which carries the response body).
 */
export function reasonOf(err: unknown): string | undefined {
  if (err instanceof ApiError) return err.body.reason
  const body = (err as { responseBody?: unknown } | null)?.responseBody
  if (typeof body !== 'string') return undefined
  try {
    return (JSON.parse(body) as { reason?: string }).reason
  } catch {
    return undefined
  }
}
