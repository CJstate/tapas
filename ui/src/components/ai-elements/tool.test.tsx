import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { Tool, ToolContent, ToolHeader } from './tool'

describe('ToolHeader', () => {
  it('shows a done step as one row that opens its code', async () => {
    render(
      <Tool>
        <ToolHeader title="Read sales.csv" name="read" state="output-available" input={{ path: 'sales.csv' }} />
        <ToolContent>details</ToolContent>
      </Tool>,
    )
    const head = screen.getByRole('button', { name: /Read sales\.csv, done/ })
    expect(head.dataset.phase).toBe('done')
    expect(head.textContent).toContain('Show code')
    await userEvent.click(head)
    expect(head.getAttribute('aria-expanded')).toBe('true')
    expect(screen.getByText('details')).toBeTruthy()
  })

  it('shows a running step with the tool name and its input', () => {
    render(
      <Tool>
        <ToolHeader title="Reading sales.csv" name="read" state="input-available" input={{ path: 'sales.csv' }} />
      </Tool>,
    )
    const head = screen.getByRole('button')
    expect(head.dataset.phase).toBe('working')
    expect(head.textContent).toContain('Running · read')
    expect(head.textContent).toContain('"path": "sales.csv"')
  })

  it('marks a failed step and offers its details', () => {
    render(
      <Tool>
        <ToolHeader title="Ran make" name="bash" state="output-error" />
      </Tool>,
    )
    const head = screen.getByRole('button', { name: /Ran make, failed/ })
    expect(head.textContent).toContain('Show details')
  })
})
