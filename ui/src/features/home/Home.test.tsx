import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import type { Workspace } from '../../api'
import { location, mockApi, renderApp } from '../../test/api'
import { allReady, me, ws } from '../../test/fixtures'
import { greeting } from '../chat/shell'
import { paintingOf } from './paintings'
import { STARTERS } from './starters'

const hoursAgo = (h: number) => new Date(Date.now() - h * 3_600_000).toISOString()

function api(items: Workspace[], chat = true) {
  return mockApi({
    'GET /api/me': { body: { ...me, displayName: 'Alice Liddell' } },
    'GET /api/workspaces': { body: { items } },
    'GET /api/shared': { body: { items: [] } },
    'GET /api/storage': { body: { notices: [] } },
    'GET /api/chat/status': { body: chat ? { enabled: true, template: 'chat' } : { enabled: false } },
  })
}

const app = (name: string, displayName: string, over: Partial<Workspace>) => ws(name, displayName, 'Running', allReady(), over)

describe('Home', () => {
  it('greets the person by first name over the painting of the day, with its credit', async () => {
    api([])
    renderApp('/')
    const weekday = new Date().toLocaleDateString(undefined, { weekday: 'long' })
    expect(await screen.findByRole('heading', { level: 1, name: `${weekday} ${greeting()}, Alice` })).toBeTruthy()
    const painting = paintingOf(new Date())
    const credit = screen.getByRole('link', { name: painting.title })
    expect(credit.getAttribute('href')).toBe(`https://www.metmuseum.org/art/collection/search/${painting.metId}`)
    expect(credit.getAttribute('target')).toBe('_blank')
    expect(screen.getByText(new RegExp(`${painting.artist}, ${painting.date}`))).toBeTruthy()
    expect(document.querySelector('time.home-date')?.textContent).toContain(String(new Date().getFullYear()))
  })

  it('shows the four most recently used apps, each with when it was used, linking to its page', async () => {
    api([
      app('sales', 'Sales dashboard', { lastActiveAt: hoursAgo(0.5) }),
      app('old', 'Old notebook', { createdAt: hoursAgo(24 * 400) }),
      app('report', 'Weekly report', { lastActiveAt: hoursAgo(24 * 30) }),
      app('fresh', 'Fresh app', { createdAt: hoursAgo(1) }),
      app('lab', 'Lab', { lastActiveAt: hoursAgo(24 * 3) }),
    ])
    renderApp('/')
    const recent = await screen.findByRole('region', { name: 'Your recent apps' })
    await within(recent).findByText('Sales dashboard')
    const links = within(recent).getAllByRole('link').filter((a) => a.classList.contains('home-tile'))
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['/apps/sales', '/apps/fresh', '/apps/lab', '/apps/report'])
    expect(links[0].textContent).toContain('Sales dashboard')
    expect(links[0].textContent).toMatch(/Today|Yesterday/)
    expect(links[1].textContent).toContain('Not opened yet')
    await userEvent.click(within(recent).getByRole('link', { name: 'View all' }))
    expect(location()).toBe('/apps')
  })

  it('points a person with no apps at making one', async () => {
    api([])
    renderApp('/')
    const recent = await screen.findByRole('region', { name: 'Your recent apps' })
    expect((await within(recent).findByRole('link', { name: 'Make your first app' })).getAttribute('href')).toBe('/apps/new')
  })

  it('opens the chat with a starter’s prompt filled in', async () => {
    api([])
    renderApp('/')
    const build = await screen.findByRole('region', { name: 'Build a new app' })
    const first = within(build).getByRole('link', { name: new RegExp(STARTERS[0].title) })
    expect(first.getAttribute('href')).toBe(`/chat?prompt=${encodeURIComponent(STARTERS[0].prompt)}`)
    expect(within(build).getAllByRole('link')).toHaveLength(STARTERS.length)
  })

  it('shows no starter ideas to a person without the chat', async () => {
    api([], false)
    renderApp('/')
    await screen.findByRole('region', { name: 'Your recent apps' })
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByRole('region', { name: 'Build a new app' })).toBeNull()
  })
})
