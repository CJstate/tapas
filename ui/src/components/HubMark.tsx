import { useEffect, useRef } from 'react'

// The animated Hub mark from the Intelligence Hub V1 design ("_Hub mark · Motion
// (code)"): a brushed ring that loops idle, thinking and done. Ported from the
// design's code layer. It draws on a canvas, in the light or dark palette of the
// theme in use, and holds still for people who ask for reduced motion.

/** The loop: idle, then thinking, then done, in seconds. */
const SEQ: [State, number][] = [
  ['idle', 1.8],
  ['think', 3.6],
  ['done', 2.8],
]
type State = 'idle' | 'think' | 'done'

/** The heavy and light strokes' colors, per theme. They are the design's own, not theme tokens. */
const TONES = {
  light: { heavy: ['#081860', '#0D268B', '#2C4ABE'], light: ['#3C5AE2', '#5674F6', '#8498F8'] },
  dark: { heavy: ['#C9D3FC', '#9DB3FF', '#E4E9FF'], light: ['#4D5F9E', '#5A6AA2', '#7085C8'] },
}

/** The arc the heavy stroke covers. */
const SPAN = Math.PI * 1.12

/** A seeded random number generator, so every ring is brushed the same way. */
function rng(seed: number) {
  let a = seed
  return () => {
    a |= 0
    a = (a + 0x6d2b79f5) | 0
    let t = Math.imul(a ^ (a >>> 15), 1 | a)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

const rgb = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16))

/** Fills a W×H area with short curved strokes that follow the circle around its center. */
function brush(x: CanvasRenderingContext2D, W: number, H: number, seed: number, tones: string[]) {
  const R = rng(seed)
  const cx = W / 2
  const cy = H / 2
  const c = tones.map(rgb)
  x.lineCap = 'round'
  for (let X = -4; X <= W + 4; X += 3.4) {
    for (let Y = -4; Y <= H + 4; Y += 3.4) {
      const px = X + (R() - 0.5) * 3
      const py = Y + (R() - 0.5) * 3
      const q = R()
      const t = q < 0.3 ? 0 : q < 0.8 ? 1 : 2
      const al = 0.55 + R() * 0.4
      const cv = R() - 0.5
      const L = 5 + R() * 3.5
      const lw = 0.9 + R() * 0.9
      const a = Math.atan2(py - cy, px - cx) + Math.PI / 2 + 0.15 * Math.sin(px * 0.05 + py * 0.03)
      const dx = (Math.cos(a) * L) / 2
      const dy = (Math.sin(a) * L) / 2
      x.beginPath()
      x.moveTo(px - dx, py - dy)
      x.quadraticCurveTo(px - dy * cv * 0.6, py + dx * cv * 0.6, px + dx, py + dy)
      x.strokeStyle = `rgba(${c[t].join(',')},${al + 0.08})`
      x.lineWidth = lw + 0.4
      x.stroke()
    }
  }
}

/** A rounded arc of a ring of radius R and thickness th, centered on angle c, in a 200×200 box. */
function sector(R: number, th: number, c: number, span: number) {
  const a0 = c - span / 2
  const a1 = c + span / 2
  const ro = R + th / 2
  const ri = R - th / 2
  const lg = span > Math.PI ? 1 : 0
  const P = (r: number, a: number) => `${(100 + r * Math.cos(a)).toFixed(2)} ${(100 + r * Math.sin(a)).toFixed(2)}`
  return new Path2D(
    `M${P(ro, a0)}A${ro} ${ro} 0 ${lg} 1 ${P(ro, a1)}A${th / 2} ${th / 2} 0 0 1 ${P(ri, a1)}A${ri} ${ri} 0 ${lg} 0 ${P(ri, a0)}A${th / 2} ${th / 2} 0 0 1 ${P(ro, a0)}Z`,
  )
}

const smooth = (v: number) => {
  const c = Math.min(1, Math.max(0, v))
  return c * c * (3 - 2 * c)
}

function isDark(): boolean {
  const theme = document.documentElement.dataset.theme
  if (theme) return theme === 'dark'
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false
}

function reducedMotion(): boolean {
  return window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false
}

/** Draws the mark on the canvas until the returned function is called. Thinking holds the spin instead of looping. */
function animate(cv: HTMLCanvasElement, thinking: boolean): () => void {
  const work = document.createElement('canvas')
  let tex: { h: HTMLCanvasElement; l: HTMLCanvasElement } | null = null
  let texScale = 0
  let dark = isDark()
  const still = reducedMotion()

  const texture = (s: number, seed: number, tones: string[]) => {
    const c = document.createElement('canvas')
    c.width = c.height = Math.ceil(260 * s)
    const x = c.getContext('2d')
    if (x) {
      x.setTransform(s, 0, 0, s, 0, 0)
      brush(x, 260, 260, seed, tones)
    }
    return c
  }

  const layer = (x: CanvasRenderingContext2D, w: number, s: number, t: HTMLCanvasElement, path: Path2D, alpha: number) => {
    const g = work.getContext('2d')
    if (!g) return
    if (work.width !== w || work.height !== w) {
      work.width = w
      work.height = w
    }
    g.setTransform(1, 0, 0, 1, 0, 0)
    g.globalCompositeOperation = 'source-over'
    g.clearRect(0, 0, w, w)
    g.setTransform(s, 0, 0, s, 0, 0)
    g.drawImage(t, -30, -30, 260, 260)
    g.globalCompositeOperation = 'destination-in'
    g.fill(path)
    x.setTransform(1, 0, 0, 1, 0, 0)
    x.globalAlpha = alpha
    x.drawImage(work, 0, 0)
    x.globalAlpha = 1
  }

  const S = thinking ? { st: 'think' as State, rot: 0.6, spin: 0.8, done: 0 } : { st: 'idle' as State, rot: 0.6, spin: 0.05, done: 0 }
  let step = 0
  let stepT = 0
  let last = performance.now()
  let raf = 0

  const draw = (dt: number) => {
    const w = Math.round(cv.clientWidth * (window.devicePixelRatio || 1))
    if (!w) return
    if (cv.width !== w || cv.height !== w) {
      cv.width = w
      cv.height = w
    }
    const s = w / 200
    if (!tex || s > texScale + 0.01) {
      texScale = s
      const tones = dark ? TONES.dark : TONES.light
      tex = { h: texture(s, 7, tones.heavy), l: texture(s, 11, tones.light) }
    }
    S.spin += ((S.st === 'think' ? 0.8 : 0.05) - S.spin) * Math.min(1, dt * 3)
    S.rot += dt * S.spin
    S.done += ((S.st === 'done' ? 1 : 0) - S.done) * Math.min(1, dt * 0.65)
    const x = cv.getContext('2d')
    if (!x) return
    x.setTransform(1, 0, 0, 1, 0, 0)
    x.clearRect(0, 0, w, w)
    const m1 = smooth(S.done / 0.65)
    const m2 = smooth((S.done - 0.35) / 0.65)
    const bc = S.rot + Math.PI
    const ls = Math.PI * 0.55 + (Math.PI * 2 - SPAN + 0.3 - Math.PI * 0.55) * m2
    const arc = sector(55, 13 + 13 * m1, bc, ls)
    layer(x, w, s, tex.h, sector(55, 26, S.rot, SPAN), 1)
    if (m1 < 0.999) layer(x, w, s, tex.l, arc, 1 - m1)
    if (m1 > 0.001) layer(x, w, s, tex.h, arc, m1)
  }

  const frame = (now: number) => {
    const dt = Math.min(0.05, (now - last) / 1000)
    last = now
    stepT += dt
    if (!thinking && stepT >= SEQ[step][1]) {
      stepT = 0
      step = (step + 1) % SEQ.length
      S.st = SEQ[step][0]
    }
    draw(dt)
    raf = requestAnimationFrame(frame)
  }

  // A theme change repaints the ring in the other palette.
  const retheme = () => {
    const next = isDark()
    if (next === dark) return
    dark = next
    tex = null
    if (still) draw(0)
  }
  const observer = new MutationObserver(retheme)
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  const scheme = window.matchMedia?.('(prefers-color-scheme: dark)')
  scheme?.addEventListener?.('change', retheme)

  if (still) draw(0)
  else raf = requestAnimationFrame(frame)

  return () => {
    cancelAnimationFrame(raf)
    observer.disconnect()
    scheme?.removeEventListener?.('change', retheme)
  }
}

/**
 * The animated Hub mark. Its size is its container's: set width and height on the class.
 * By default it loops idle, thinking and done; `thinking` keeps it spinning, as a loading mark.
 */
export function HubMark({ className = 'hub-mark', thinking = false }: { className?: string; thinking?: boolean }) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const cv = ref.current
    // jsdom has no 2D canvas: tests render the frame without the drawing.
    if (!cv || typeof Path2D === 'undefined' || !cv.getContext('2d')) return
    return animate(cv, thinking)
  }, [thinking])
  return (
    <span className={className} aria-hidden="true">
      <canvas ref={ref} />
    </span>
  )
}
