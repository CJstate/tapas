import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Avatar } from './Avatar'

describe('Avatar', () => {
  it('shows the first letter of the name, upper case, hidden from screen readers', () => {
    const { container } = render(<Avatar name="alice" />)
    const avatar = container.querySelector('.avatar')
    expect(avatar?.textContent).toBe('A')
    expect(avatar?.getAttribute('aria-hidden')).toBe('true')
    expect(container.querySelector('img, svg')).toBeNull()
  })

  it('takes a whole character, not half of one', () => {
    const { container } = render(<Avatar name="  Émile" />)
    expect(container.querySelector('.avatar')?.textContent).toBe('É')
  })
})
