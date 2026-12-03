import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Reasoning, ReasoningTrigger } from './reasoning'

describe('ReasoningTrigger', () => {
  it('says how long pi thought, in the singular for one second', () => {
    const { rerender } = render(
      <Reasoning duration={1} defaultOpen={false}>
        <ReasoningTrigger />
      </Reasoning>,
    )
    expect(screen.getByRole('button').textContent).toBe('Thought for 1 second')
    rerender(
      <Reasoning duration={4} defaultOpen={false}>
        <ReasoningTrigger />
      </Reasoning>,
    )
    expect(screen.getByRole('button').textContent).toBe('Thought for 4 seconds')
  })
})
