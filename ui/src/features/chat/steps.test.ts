import { describe, expect, it } from 'vitest'
import { stepTitle } from './steps'

describe('stepTitle', () => {
  it("says what pi's tools do, in the present while they run and the past once done", () => {
    expect(stepTitle('read', { path: 'data/sales.csv' }, true)).toBe('Reading sales.csv')
    expect(stepTitle('read', { path: 'data/sales.csv' }, false)).toBe('Read sales.csv')
    expect(stepTitle('write', { path: 'app.py' }, false)).toBe('Wrote app.py')
    expect(stepTitle('edit', { path: 'app.py' }, false)).toBe('Edited app.py')
    expect(stepTitle('bash', { command: 'ls -la\necho done' }, false)).toBe('Ran ls -la')
    expect(stepTitle('grep', { pattern: 'TODO' }, false)).toBe('Searched for TODO')
    expect(stepTitle('ls', {}, false)).toBe('Listed the folder')
  })

  it('falls back to plain words when the input is missing, and to the name for other tools', () => {
    expect(stepTitle('read', undefined, false)).toBe('Read a file')
    expect(stepTitle('bash', { command: '' }, true)).toBe('Running a command')
    expect(stepTitle('google_calendar_insert', { x: 1 }, false)).toBe('Google calendar insert')
  })

  it('cuts a long command to one short line', () => {
    const title = stepTitle('bash', { command: 'x'.repeat(200) }, false)
    expect(title.length).toBeLessThanOrEqual(64)
    expect(title.endsWith('…')).toBe(true)
  })
})
