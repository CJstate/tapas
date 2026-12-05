import { useEffect } from 'react'

/** The CSS variable that holds the height of the visible part of the window. */
export const VISIBLE_HEIGHT_VAR = '--visible-height'

/**
 * While active, keeps --visible-height on the root at the height of the part
 * of the window the person can see. On iOS the keyboard covers the page
 * instead of shrinking it, and 100dvh stays the full height, so a page sized
 * by 100dvh hides its foot under the keyboard and Safari scrolls the whole
 * page up to show the focused field. Sized by this variable, the page ends at
 * the top of the keyboard and nothing needs to scroll.
 */
export function useVisibleHeight(active: boolean) {
  useEffect(() => {
    const vv = window.visualViewport
    if (!active || !vv) return
    const root = document.documentElement
    const update = () => {
      root.style.setProperty(VISIBLE_HEIGHT_VAR, `${Math.round(vv.height)}px`)
      // Safari scrolls the page to bring the field above the keyboard; the
      // page now fits, so put it back.
      if (window.scrollY !== 0) window.scrollTo(0, 0)
    }
    update()
    vv.addEventListener('resize', update)
    vv.addEventListener('scroll', update)
    return () => {
      vv.removeEventListener('resize', update)
      vv.removeEventListener('scroll', update)
      root.style.removeProperty(VISIBLE_HEIGHT_VAR)
    }
  }, [active])
}
