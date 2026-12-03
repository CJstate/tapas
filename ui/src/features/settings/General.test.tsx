import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it } from 'vitest'
import { mockApi, renderApp } from '../../test/api'
import { me } from '../../test/fixtures'

const sha = '0123456789abcdef0123456789abcdef01234567'

function api(info: object) {
  mockApi({ 'GET /api/me': { body: me }, 'GET /api/info': { body: info } })
}

afterEach(() => document.documentElement.removeAttribute('data-theme'))

describe('Settings, General', () => {
  it('is the first section of Settings, and where Settings opens', async () => {
    api({ apiDocs: false, version: 'v0.2.22', commit: sha })
    renderApp('/settings')
    const sections = await screen.findByRole('navigation', { name: 'Settings sections' })
    const first = sections.querySelector('a')
    expect(first?.textContent).toBe('General')
    expect(first?.getAttribute('href')).toBe('/settings')
    expect(first?.classList.contains('active')).toBe(true)
  })

  it('switches the appearance, and remembers it', async () => {
    api({ apiDocs: false, version: 'v0.2.22', commit: sha })
    renderApp('/settings')
    const group = await screen.findByRole('radiogroup', { name: 'Appearance' })
    expect(group).toBeTruthy()
    await userEvent.click(screen.getByRole('radio', { name: 'Dark' }))
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
    expect(screen.getByRole('radio', { name: 'Dark' }).getAttribute('aria-checked')).toBe('true')
    await userEvent.click(screen.getByRole('radio', { name: 'System' }))
    expect(document.documentElement.hasAttribute('data-theme')).toBe(false)
  })

  it('links the running release to its release page', async () => {
    api({ apiDocs: false, version: 'v0.2.22', commit: sha })
    renderApp('/settings')
    const version = await screen.findByRole('link', { name: 'v0.2.22' })
    expect(version.getAttribute('href')).toBe('https://github.com/nebari-dev/tapas/releases/tag/v0.2.22')
  })

  it('shows a dev build by its short commit, linking to the commit', async () => {
    api({ apiDocs: false, version: 'dev', commit: sha })
    renderApp('/settings')
    const version = await screen.findByRole('link', { name: 'dev+0123456' })
    expect(version.getAttribute('href')).toBe(`https://github.com/nebari-dev/tapas/commit/${sha}`)
  })
})
