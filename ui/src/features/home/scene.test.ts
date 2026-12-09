import { describe, expect, it } from 'vitest'
import { heroDate, heroScene, heroSummary, nextHeroChange, timeOfDay } from './scene'

// November 23, 2026 is a Monday.
const at = (day: number, hour: number, minute = 0) => new Date(2026, 10, day, hour, minute)

describe('timeOfDay', () => {
  it('is morning until noon, afternoon until 6 PM, then evening', () => {
    expect(timeOfDay(at(23, 0))).toBe('morning')
    expect(timeOfDay(at(23, 11, 59))).toBe('morning')
    expect(timeOfDay(at(23, 12))).toBe('afternoon')
    expect(timeOfDay(at(23, 17, 59))).toBe('afternoon')
    expect(timeOfDay(at(23, 18))).toBe('evening')
    expect(timeOfDay(at(23, 23, 59))).toBe('evening')
  })
})

describe('heroScene', () => {
  it('gives each weekday its own illustration for each part of the day', () => {
    const week = (hour: number) => [23, 24, 25, 26, 27].map((d) => heroScene(at(d, hour)).scene)
    expect(week(9)).toEqual(['sunrise', 'coffee', 'tree', 'seedling', 'mountains'])
    expect(week(14)).toEqual(['sailboat', 'clouds', 'kite', 'balloon', 'wheat'])
    expect(week(20)).toEqual(['sunset', 'moon', 'city', 'lighthouse', 'aurora'])
  })

  it('borrows Friday for Saturday and Monday for Sunday', () => {
    expect([9, 14, 20].map((h) => heroScene(at(28, h)).scene)).toEqual(['mountains', 'wheat', 'aurora'])
    expect([9, 14, 20].map((h) => heroScene(at(29, h)).scene)).toEqual(['sunrise', 'sailboat', 'sunset'])
  })
})

describe('nextHeroChange', () => {
  it('is noon, 6 PM or midnight, whichever comes first', () => {
    expect(nextHeroChange(at(23, 9, 30))).toEqual(at(23, 12))
    expect(nextHeroChange(at(23, 12))).toEqual(at(23, 18))
    expect(nextHeroChange(at(23, 23, 59))).toEqual(at(24, 0))
  })

  it('rolls over the end of a month', () => {
    expect(nextHeroChange(at(30, 20))).toEqual(new Date(2026, 11, 1, 0))
  })
})

describe('heroDate', () => {
  it('writes the day with its ordinal, then the month and year', () => {
    expect(heroDate(at(26, 9))).toBe('26th November 2026')
    expect([1, 2, 3, 4, 11, 12, 13, 21, 22, 23, 30].map((d) => heroDate(at(d, 9)).split(' ')[0])).toEqual([
      '1st',
      '2nd',
      '3rd',
      '4th',
      '11th',
      '12th',
      '13th',
      '21st',
      '22nd',
      '23rd',
      '30th',
    ])
  })
})

describe('heroSummary', () => {
  it('says what waits and what runs next', () => {
    expect(heroSummary(2, { name: 'Pipeline sync', at: '10:00 AM' }, 1)).toBe('2 updates need you. Next up: Pipeline sync at 10:00 AM.')
    expect(heroSummary(1, undefined, 0)).toBe('1 update needs you.')
  })

  it('says the day is done once every workflow has run', () => {
    expect(heroSummary(0, undefined, 1)).toBe("Today's workflow has run.")
    expect(heroSummary(0, undefined, 3)).toBe("Today's 3 workflows have run.")
  })

  it('says so when nothing waits', () => {
    expect(heroSummary(0, undefined, 0)).toBe('Nothing is waiting on you.')
  })
})
