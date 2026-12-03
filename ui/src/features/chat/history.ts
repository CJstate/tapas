import type { ChatConversation } from '../../api'

/** Conversations under one heading of the sidebar's list: Today, Yesterday, and so on. */
export interface DayGroup {
  label: string
  items: ChatConversation[]
}

/** Midnight at the start of d's local day. */
function startOfDay(d: Date): number {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

const DAY = 86_400_000

/** Which heading a conversation last changed at goes under, in the person's calendar. */
function bucket(at: string, now: Date): string {
  const t = Date.parse(at)
  if (Number.isNaN(t)) return 'Older'
  const today = startOfDay(now)
  const then = startOfDay(new Date(t))
  if (then >= today) return 'Today'
  if (then >= today - DAY) return 'Yesterday'
  if (then >= today - 7 * DAY) return 'Previous 7 days'
  if (then >= today - 30 * DAY) return 'Previous 30 days'
  return 'Older'
}

/** Conversations, newest first as given, under headings by when each last changed; empty headings are left out. */
export function groupByDay(items: ChatConversation[], now = new Date()): DayGroup[] {
  const groups: DayGroup[] = []
  for (const c of items) {
    const label = bucket(c.updatedAt || c.createdAt, now)
    const last = groups.at(-1)
    if (last?.label === label) last.items.push(c)
    else groups.push({ label, items: [c] })
  }
  return groups
}

/** The conversations whose title has every word of query, in any case. */
export function matching(items: ChatConversation[], query: string): ChatConversation[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (words.length === 0) return items
  return items.filter((c) => {
    const title = (c.title || 'Untitled conversation').toLowerCase()
    return words.every((w) => title.includes(w))
  })
}
