import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Reasoning, ReasoningTrigger } from './reasoning'

describe('ReasoningTrigger', () => {
  it('says how long pi thought, in seconds', () => {
    const { rerender } = render(
      <Reasoning duration={1} defaultOpen={false}>
        <ReasoningTrigger />
      </Reasoning>,
    )
    expect(screen.getByRole('button').textContent).toBe('Thought for 1s')
    rerender(
      <Reasoning duration={4} defaultOpen={false}>
        <ReasoningTrigger />
      </Reasoning>,
    )
    expect(screen.getByRole('button').textContent).toBe('Thought for 4s')
  })

  it('spins the mark while pi thinks, then keeps the same mark and closes it', () => {
    const { container, rerender } = render(
      <Reasoning isStreaming defaultOpen={false}>
        <ReasoningTrigger />
      </Reasoning>,
    )
    const mark = container.querySelector('.hub-mark')
    expect(mark?.getAttribute('data-state')).toBe('thinking')
    rerender(
      <Reasoning isStreaming={false} defaultOpen={false}>
        <ReasoningTrigger />
      </Reasoning>,
    )
    expect(container.querySelector('.hub-mark')).toBe(mark)
    expect(mark?.getAttribute('data-state')).toBe('done')
  })
})
