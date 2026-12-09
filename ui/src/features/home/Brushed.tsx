import { useLayoutEffect, useRef } from 'react'

/**
 * A brushed drawing from src/assets/home, put in the page as SVG so its
 * strokes can paint in one after another over `seconds` (motion.css draws
 * them, and leaves them drawn for a person who asks for less motion). The
 * markup is one of our own files, never anything a person or the gateway sent.
 */
export function Brushed({ svg, seconds, className }: { svg: string; seconds: number; className?: string }) {
  const ref = useRef<HTMLSpanElement>(null)
  // Runs again for a new drawing: it has new strokes to time.
  useLayoutEffect(() => {
    const strokes = ref.current?.querySelectorAll<SVGPathElement>('path[stroke-linecap]')
    if (!strokes) return
    strokes.forEach((stroke, i) => {
      // A path one unit long lets one dash length draw any stroke from end to end.
      stroke.setAttribute('pathLength', '1')
      stroke.style.animationDelay = `${((i / strokes.length) * seconds).toFixed(3)}s`
    })
  }, [svg, seconds])
  return (
    <span
      ref={ref}
      className={className ? `brushed ${className}` : 'brushed'}
      aria-hidden="true"
      dangerouslySetInnerHTML={{ __html: svg }}
    />
  )
}
