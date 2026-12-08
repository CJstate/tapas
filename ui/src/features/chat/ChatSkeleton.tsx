/**
 * Stands in for a saved conversation while it loads: the shapes of a
 * question and a reply, twice. It shows only once the wait is long enough
 * to notice, so a conversation that loads at once does not flash it.
 */
export function ChatSkeleton() {
  return (
    <div className="chat-skeleton" role="status">
      <span className="sr-only">Loading the conversation…</span>
      <div className="chat-skeleton-rows" aria-hidden="true">
        <span className="chat-skeleton-asked" style={{ width: '46%' }} />
        <span className="chat-skeleton-line" style={{ width: '88%' }} />
        <span className="chat-skeleton-line" style={{ width: '94%' }} />
        <span className="chat-skeleton-line" style={{ width: '61%' }} />
        <span className="chat-skeleton-asked" style={{ width: '32%' }} />
        <span className="chat-skeleton-line" style={{ width: '90%' }} />
        <span className="chat-skeleton-line" style={{ width: '72%' }} />
      </div>
    </div>
  )
}
