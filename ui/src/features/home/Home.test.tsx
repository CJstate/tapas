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

/** A person whose chat app is in the given phase, or who has none; the start makes it run. */
function chatApi(phase: string | undefined, startOnHome = true, agentMode = 'platform') {
  let now = phase
  let saved: object[] = []
  const calls = mockApi({
    'GET /api/me': { body: me },
    'GET /api/ai/agent': { body: { mode: agentMode, template: 'pi', templateName: 'pi', available: agentMode !== 'login' } },
    'GET /api/templates': { body: { items: [{ name: 'chat', displayName: 'pi chat', kind: 'chat', hidden: true, sample: { title: 'Starter project', file: '', command: '' } }] } },
    'POST /api/workspaces': () => {
      now = 'Starting'
      return { status: 201, body: ws('pi-chat', 'pi chat', 'Starting', allReady(), { template: 'chat', kind: 'chat' }) }
    },
    'GET /api/workspaces/pi-chat': () => {
      now = 'Running'
      return { body: ws('pi-chat', 'pi chat', 'Running', allReady(), { template: 'chat', kind: 'chat' }) }
    },
    'GET /api/workspaces': { body: { items: [] } },
    'GET /api/shared': { body: { items: [] } },
    'GET /api/storage': { body: { notices: [] } },
    'GET /api/chat/status': () => {
      // The start answers Starting; by the next read the app runs.
      if (now === 'Starting') now = 'Running'
      const phase = now
      return { body: { enabled: true, template: 'chat', ...(startOnHome ? { startOnHome } : {}), ...(phase ? { app: { name: 'pi-chat', phase } } : {}) } }
    },
    'POST /api/workspaces/pi-chat/start': () => {
      now = 'Starting'
      saved = [{ id: 'c1', title: 'Plan the offsite', createdAt: hoursAgo(2), updatedAt: hoursAgo(1) }]
      return { body: ws('pi-chat', 'pi chat', 'Starting', allReady(), { template: 'chat', kind: 'chat' }) }
    },
    'GET /api/chat/conversations': () =>
      now === 'Running' ? { body: { items: saved } } : { status: 409, body: { title: 'Your chat app is not running.', reason: 'ChatNotRunning' } },
  })
  return calls
}

describe('Home', () => {
  it('starts a stopped chat app in the background, and lists the conversations once it runs', async () => {
    const calls = chatApi('Stopped')
    renderApp('/')
    const all = await screen.findByRole('navigation', { name: 'All' })
    expect(await within(all).findByText('Starting your chat app…')).toBeTruthy()
    expect(await within(all).findByRole('link', { name: 'Plan the offsite' }, { timeout: 8000 })).toBeTruthy()
    expect(within(all).queryByText('Starting your chat app…')).toBeNull()
    expect(calls.count('POST', '/api/workspaces/pi-chat/start')).toBe(1)
  }, 10_000)

  it('says in Conversations that the chat app is starting while Home starts it, not that it is stopped', async () => {
    chatApi('Stopped')
    renderApp('/')
    const all = await screen.findByRole('navigation', { name: 'All' })
    await within(all).findByText('Starting your chat app…')
    await userEvent.click(within(all).getByRole('button', { name: 'All conversations' }))
    const sheet = await screen.findByRole('dialog', { name: 'Conversations' })
    expect(within(sheet).getByText(/Starting your chat app/)).toBeTruthy()
    expect(within(sheet).queryByRole('button', { name: 'Start your chat app' })).toBeNull()
  })

  it('creates no chat app for a person who has none', async () => {
    const calls = chatApi(undefined)
    renderApp('/')
    await screen.findByRole('region', { name: 'Your recent apps' })
    await new Promise((r) => setTimeout(r, 20))
    expect(calls.calls.filter((c) => c.method !== 'GET')).toEqual([])
  })

  it('offers to create the chat app for a person who has none, and follows it until it runs', async () => {
    const calls = chatApi(undefined)
    renderApp('/')
    const setup = (await screen.findByText('Set up your chat with pi')).closest('.banner') as HTMLElement
    await userEvent.click(within(setup).getByRole('button', { name: 'Create chat app' }))
    expect(await screen.findByText('Your chat app is ready', {}, { timeout: 8000 })).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Start a chat' }).getAttribute('href')).toBe('/chat')
    expect(calls.count('POST', '/api/workspaces')).toBe(1)
    expect(calls.calls.find((c) => c.method === 'POST' && c.path === '/api/workspaces')?.body).toEqual({ displayName: 'pi chat', template: 'chat', sample: true })
  }, 10_000)

  it('offers no chat app to create to a person who has one, or when pi has no model', async () => {
    chatApi('Running')
    const { unmount } = renderApp('/')
    await screen.findByRole('region', { name: 'Your recent apps' })
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByText('Set up your chat with pi')).toBeNull()
    unmount()
    chatApi(undefined, true, 'login')
    renderApp('/')
    await screen.findByRole('region', { name: 'Your recent apps' })
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByText('Set up your chat with pi')).toBeNull()
  })

  it('starts nothing when an admin turned the start on Home off', async () => {
    const calls = chatApi('Stopped', false)
    renderApp('/')
    await screen.findByRole('region', { name: 'Your recent apps' })
    await new Promise((r) => setTimeout(r, 20))
    expect(calls.count('POST', '/api/workspaces/pi-chat/start')).toBe(0)
  })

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
