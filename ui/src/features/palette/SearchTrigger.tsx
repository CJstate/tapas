import { Search } from 'lucide-react'
import type { Ref } from 'react'

const isMac = () => /mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent)

/** The palette shortcut on this computer, as the sidebar shows it. */
function shortcut(): string {
  return isMac() ? '⌘K' : 'Ctrl+K'
}

/** The sidebar's Search item: opens the palette, with its shortcut beside the label. */
export function SearchTrigger({ onOpen, ref }: { onOpen: () => void; ref?: Ref<HTMLButtonElement> }) {
  return (
    <button
      ref={ref}
      type="button"
      className="side-item"
      aria-label="Search"
      title="Search"
      aria-haspopup="dialog"
      aria-keyshortcuts="Meta+K Control+K"
      onClick={onOpen}
    >
      <Search size={20} strokeWidth={1.75} aria-hidden="true" />
      <span className="lbl">Search</span>
      <span className="side-keys" aria-hidden="true">
        {shortcut()}
      </span>
    </button>
  )
}
