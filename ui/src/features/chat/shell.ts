import { useSyncExternalStore } from 'react'
import { flushSync } from 'react-dom'

// What the chat tells the app shell: the open conversation's title, shown
// in the slim header. Kept outside React so the shell need not wrap the
// chat in a provider.
let title = ''
const listeners = new Set<() => void>()

export function setChatTitle(next: string) {
  if (next === title) return
  title = next
  for (const l of listeners) l()
}

export function useChatTitle(): string {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => title,
  )
}

/** The title of a conversation: its first message's first line, cut short. */
export function titleOf(text: string): string {
  const line = text.trim().split('\n')[0].trim()
  return line.length > 80 ? `${line.slice(0, 79).trimEnd()}…` : line
}

/** "Good morning", "Good afternoon" or "Good evening", by the person's clock. */
export function greeting(now = new Date()): string {
  const h = now.getHours()
  return h < 12 ? 'Good morning' : h < 18 ? 'Good afternoon' : 'Good evening'
}

/** Whether a path is the chat (a new conversation or an open one), where the shell shows the slim header. */
export function isChatPath(pathname: string): boolean {
  return pathname === '/chat' || pathname.startsWith('/chat/')
}

/** The chat with prompt waiting in its composer, unsent: where Home's starter ideas and briefs lead. */
export function chatWithPrompt(prompt: string): string {
  return `/chat?prompt=${encodeURIComponent(prompt)}`
}

/**
 * Runs update as a view transition: the composer glides from the middle of
 * the screen to the bottom (pages.css names it). A plain update where the
 * browser has no view transitions, and an instant swap when the person asks
 * for less motion.
 */
export function withTransition(update: () => void) {
  const reduce = typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
  if (reduce || typeof document.startViewTransition !== 'function') {
    update()
    return
  }
  document.startViewTransition(() => flushSync(update))
}
