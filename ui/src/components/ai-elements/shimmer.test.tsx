import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Shimmer } from './shimmer'

describe('Shimmer', () => {
  it('draws its words in a Tapas color, not an undefined shadcn variable that leaves them invisible', () => {
    render(<Shimmer>Thinking...</Shimmer>)
    const words = screen.getByText('Thinking...')
    const style = words.getAttribute('style') ?? ''
    expect(style).toContain('var(--text-2)')
    expect(style).not.toContain('--color-')
    expect(words.className).not.toContain('--color-')
  })
})
