import { useSyncExternalStore } from 'react'

const QUERY = '(prefers-color-scheme: dark)'

function subscribe(changed: () => void): () => void {
  const observer = new MutationObserver(changed)
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  const scheme = window.matchMedia?.(QUERY)
  scheme?.addEventListener?.('change', changed)
  return () => {
    observer.disconnect()
    scheme?.removeEventListener?.('change', changed)
  }
}

function dark(): boolean {
  const chosen = document.documentElement.dataset.theme
  if (chosen) return chosen === 'dark'
  return window.matchMedia?.(QUERY).matches ?? false
}

/** Whether the page is in the dark theme: the person's choice (`data-theme`), else the OS setting. Follows changes to either. */
export function useDark(): boolean {
  return useSyncExternalStore(subscribe, dark, () => false)
}
