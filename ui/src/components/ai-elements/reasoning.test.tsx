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
})
