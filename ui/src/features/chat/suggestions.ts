import { CalendarDays, ChartColumn, ClipboardCheck, PanelLeft, type LucideIcon } from 'lucide-react'

/** A prompt suggestion under a new chat's composer: choosing it fills the composer. */
export interface Suggestion {
  label: string
  icon: LucideIcon
  /** The icon's color, so the chips are easy to tell apart. */
  tone: 'blue' | 'amber' | 'green' | 'navy'
  prompt: string
}

export const SUGGESTIONS: Suggestion[] = [
  {
    label: 'Build a request board',
    icon: PanelLeft,
    tone: 'blue',
    prompt: 'Build me a board app for team requests, with columns for New, In progress and Done, and cards I can drag between them.',
  },
  {
    label: 'Build a review checklist',
    icon: ClipboardCheck,
    tone: 'amber',
    prompt: 'Build me a review checklist app: a list of checks with owners, a status for each, and a summary of what is left.',
  },
  {
    label: 'Build a team calendar',
    icon: CalendarDays,
    tone: 'green',
    prompt: 'Build me a team calendar app that shows who is out and what is due each week, from a CSV in my home folder.',
  },
  {
    label: 'Build a sales chart',
    icon: ChartColumn,
    tone: 'navy',
    prompt: 'Build me an app that charts sales by month from a CSV in my home folder, with a filter by region.',
  },
]
