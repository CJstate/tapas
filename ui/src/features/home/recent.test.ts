import { describe, expect, it } from 'vitest'
import type { Workspace } from '../../api'
import { allReady, ws } from '../../test/fixtures'
import { paintingOf, PAINTINGS } from './paintings'
import { recentApps, usedLabel } from './recent'

// Thursday, December 3, 2026, at 10:00 local time.
const now = new Date(2026, 11, 3, 10, 0)
const at = (y: number, m: number, d: number, h = 9) => new Date(y, m, d, h).toISOString()

describe('usedLabel', () => {
  it('names the day in the person’s calendar', () => {
    expect(usedLabel(at(2026, 11, 3, 1), now)).toBe('Today')
    expect(usedLabel(at(2026, 11, 2, 23), now)).toBe('Yesterday')
    expect(usedLabel(at(2026, 10, 30), now)).toBe('This week') // Monday
    expect(usedLabel(at(2026, 10, 28), now)).toBe('Last 7 days') // the Saturday before
    expect(usedLabel(at(2026, 10, 20), now)).toMatch(/Nov/)
    expect(usedLabel(at(2025, 10, 20), now)).toMatch(/2025/)
  })

  it('says an app nobody opened yet was not opened', () => {
    expect(usedLabel(undefined, now)).toBe('Not opened yet')
    expect(usedLabel('not a date', now)).toBe('Not opened yet')
  })
})

describe('recentApps', () => {
  const app = (name: string, over: Partial<Workspace>) => ws(name, name, 'Running', allReady(), over)

  it('puts the most recently used first, falls back to when an app was made, and leaves out previews', () => {
    const items = [
      app('old', { createdAt: at(2026, 0, 1), lastActiveAt: at(2026, 5, 1) }),
      app('fresh', { createdAt: at(2026, 11, 2) }),
      app('busy', { createdAt: at(2025, 0, 1), lastActiveAt: at(2026, 11, 3) }),
      app('preview', { createdAt: at(2026, 11, 3), lastActiveAt: at(2026, 11, 3, 11), previewOf: { name: 'busy', pullNumber: 4 } }),
      app('mid', { createdAt: at(2026, 0, 1), lastActiveAt: at(2026, 10, 1) }),
      app('last', { createdAt: at(2024, 0, 1) }),
    ]
    expect(recentApps(items).map((w) => w.name)).toEqual(['busy', 'fresh', 'mid', 'old'])
  })
})

describe('paintingOf', () => {
  it('keeps one painting all day and moves to the next one the next day', () => {
    const morning = paintingOf(new Date(2026, 11, 3, 0, 5))
    expect(paintingOf(new Date(2026, 11, 3, 23, 55))).toBe(morning)
    const next = paintingOf(new Date(2026, 11, 4, 8))
    expect(PAINTINGS.indexOf(next)).toBe((PAINTINGS.indexOf(morning) + 1) % PAINTINGS.length)
  })
})
