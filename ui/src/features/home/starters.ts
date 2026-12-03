/** A starter idea under "Build a new app": its card, and the prompt the chat gets. */
export interface Starter {
  title: string
  /** The drawing on the card: board columns, or bars of a chart. */
  preview: 'board' | 'bars'
  /** The word on the drawing. */
  tag: string
  prompt: string
}

/** One fixed list for everyone, for now; ideas picked per person can come later. */
export const STARTERS: Starter[] = [
  {
    title: 'Review board for requests',
    preview: 'board',
    tag: 'Review',
    prompt:
      'Build me a review board app: requests move through columns for New, In review and Done. Each card shows a title, who asked and when, and I can drag cards between columns. Keep the data in a file in my home folder.',
  },
  {
    title: 'Project timeline overview',
    preview: 'bars',
    tag: 'Project',
    prompt:
      'Build me a project timeline app: a list of milestones with owners and due dates, a chart of work done per week, and a view of what is late. Start with sample data I can replace with a CSV from my home folder.',
  },
]
