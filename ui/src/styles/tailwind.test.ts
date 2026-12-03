import { describe, expect, it } from 'vitest'
import tailwindCss from './tailwind.css?raw'
import themeCss from './theme.css?raw'

// The custom properties set in the `@theme inline reference` block, the map from Tailwind's names to Tapas tokens.
function mapped(): [string, string][] {
  const start = tailwindCss.indexOf('@theme inline reference {')
  if (start < 0) throw new Error('no @theme inline reference block')
  const body = tailwindCss.slice(start, tailwindCss.indexOf('}', start))
  return [...body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)].map((d) => [d[1], d[2].trim()])
}

const tapasTokens = new Set([...themeCss.matchAll(/(--[\w-]+)\s*:/g)].map((d) => d[1]))

describe('tailwind.css', () => {
  it('maps only Tailwind theme names, never shadcn variables Tapas uses with another meaning', () => {
    for (const [name] of mapped()) expect(name).toMatch(/^--(color|radius|font|shadow|text)-/)
    // shadcn's own --accent, --border, --radius and the rest would replace the Tapas tokens of the same name.
    const defined = [...tailwindCss.replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/(--[\w-]+)\s*:/g)].map((d) => d[1])
    for (const name of ['--accent', '--border', '--radius', '--background', '--foreground', '--primary', '--ring']) {
      expect(defined).not.toContain(name)
    }
  })

  it('points every mapped name at a token theme.css defines, so light and dark follow it', () => {
    const map = mapped()
    expect(map.length).toBeGreaterThan(0)
    for (const [name, value] of map) {
      const refs = [...value.matchAll(/var\((--[\w-]+)\)/g)].map((d) => d[1])
      expect(refs.length, name).toBeGreaterThan(0)
      for (const ref of refs) expect(tapasTokens.has(ref), `${name} uses ${ref}`).toBe(true)
    }
  })

  it('leaves out the Tailwind reset, so the existing pages do not shift', () => {
    expect(tailwindCss).not.toMatch(/@import\s+['"]tailwindcss['"]/)
    expect(tailwindCss).not.toMatch(/preflight\.css/)
  })
})

// Every component's source, to find the Tailwind utilities it uses.
const sources = import.meta.glob(['../**/*.tsx', '!../**/*.test.tsx'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>

describe('Tailwind utilities in components', () => {
  const names = new Set(mapped().map(([n]) => n))
  // A size with no token behind it makes no CSS at all, so the part silently loses its corners or its size.
  const uses = (re: RegExp) =>
    Object.entries(sources).flatMap(([file, src]) => [...src.matchAll(re)].map((m) => ({ file, cls: m[0], size: m[1] })))

  it('uses only radius sizes the Tapas scale defines', () => {
    const missing = uses(/\brounded(?:-(?:[trblse]|tl|tr|bl|br|ss|se|es|ee))?-(xs|sm|md|lg|xl|[2-9]xl)\b/g).filter((u) => !names.has(`--radius-${u.size}`))
    expect(missing).toEqual([])
  })

  it('uses only text sizes the Tapas type scale defines', () => {
    const missing = uses(/\btext-(xs|sm|base|lg|xl|[2-9]xl)\b/g).filter((u) => !names.has(`--text-${u.size}`))
    expect(missing).toEqual([])
  })

  it('sets no arbitrary radius or text size, so the scale stays the only source', () => {
    // The tooltip arrow is a 10px square turned 45 degrees: its 2px is the tip's shape, not a corner of the design.
    const allowed = (u: { file: string; cls: string }) => u.file.endsWith('/ui/tooltip.tsx') && u.cls === 'rounded-[2px]'
    expect(uses(/\b(?:rounded|text)-\[[\d.]+(?:px|rem|em)\]/g).filter((u) => !allowed(u))).toEqual([])
  })
})
