import { describe, expect, it } from 'vitest'
import { groupByDay, matching } from './history'

// Thursday, December 3, 2026, at 10:00 local time.
const now = new Date(2026, 11, 3, 10, 0)
const conv = (id: string, title: string, d: Date) => ({ id, title, createdAt: d.toISOString(), updatedAt: d.toISOString() })

describe('groupByDay', () => {
  it('puts conversations under Today, Yesterday, Previous 7 days, Previous 30 days and Older, leaving out empty ones', () => {
    const items = [
      conv('a', 'A', new Date(2026, 11, 3, 8)),
      conv('b', 'B', new Date(2026, 11, 2, 22)),
      conv('c', 'C', new Date(2026, 10, 28)),
      conv('d', 'D', new Date(2026, 10, 10)),
      conv('e', 'E', new Date(2026, 5, 1)),
    ]
    expect(groupByDay(items, now).map((g) => [g.label, g.items.map((c) => c.id)])).toEqual([
      ['Today', ['a']],
      ['Yesterday', ['b']],
      ['Previous 7 days', ['c']],
      ['Previous 30 days', ['d']],
      ['Older', ['e']],
    ])
    expect(groupByDay([conv('a', 'A', now), conv('b', 'B', now)], now)).toEqual([{ label: 'Today', items: [expect.anything(), expect.anything()] }])
  })
})

describe('matching', () => {
  it('keeps the conversations whose title has every word, in any case', () => {
    const items = [conv('a', 'Chart sales by month', now), conv('b', 'Write a FastAPI service', now), conv('c', '', now)]
    expect(matching(items, '  ').map((c) => c.id)).toEqual(['a', 'b', 'c'])
    expect(matching(items, 'SALES month').map((c) => c.id)).toEqual(['a'])
    expect(matching(items, 'untitled').map((c) => c.id)).toEqual(['c'])
  })
})
