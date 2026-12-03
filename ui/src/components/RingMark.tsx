import ring from '../assets/brand/ring.webp'
import ringDark from '../assets/brand/ring-dark.webp'

/**
 * The ring mark from the Intelligence Hub V1 design (brand/ring-mark.png, 256px here).
 * The dark theme's copy keeps each stroke's hue and inverts its lightness, so the navy reads on dark grounds.
 */
export function RingMark({ className = 'brand-mark' }: { className?: string }) {
  return (
    <>
      <img className={`${className} brand-logo-light`} src={ring} alt="" />
      <img className={`${className} brand-logo-dark`} src={ringDark} alt="" />
    </>
  )
}
