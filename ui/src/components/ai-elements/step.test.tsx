import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { FileViewer } from './code-block'
import { Step, StepContent, StepHeader, StepLive } from './step'

describe('Step', () => {
  it('shows a done step as one line that opens its detail', async () => {
    render(
      <Step>
        <StepHeader title="Read sales.csv" said="done" />
        <StepContent>details</StepContent>
      </Step>,
    )
    const head = screen.getByRole('button', { name: /Read sales\.csv\s*, done/ })
    expect(screen.queryByText('details')).toBeNull()
    await userEvent.click(head)
    expect(head.getAttribute('aria-expanded')).toBe('true')
    expect(screen.getByText('details')).toBeTruthy()
  })

  it('shows a state the title does not say, once for the eye and once for a screen reader', () => {
    render(
      <Step>
        <StepHeader title="Ran make" said="failed" shown="Failed" tone="error" />
      </Step>,
    )
    const head = screen.getByRole('button', { name: /Ran make\s*, failed/ })
    expect(head.textContent).toContain('Failed')
    expect(head.querySelector('.work-step-state')?.getAttribute('aria-hidden')).toBe('true')
  })
})

describe('StepLive', () => {
  it('shows what pi is doing and what it writes, for the eye only', () => {
    const { container } = render(<StepLive title="Writing app.py" caption="Writing code" text={'import os\nprint(os.name)'} language="python" />)
    expect(screen.getByText('Writing app.py')).toBeTruthy()
    expect(screen.getByText('Writing code')).toBeTruthy()
    const stream = container.querySelector('.work-live-stream')
    expect(stream?.textContent).toContain('print(os.name)')
    expect(stream?.getAttribute('aria-hidden')).toBe('true')
  })

  it('has no caption when the title says it all, and says its state to a screen reader', () => {
    const { container } = render(<StepLive title="Thinking" said="running" text="Look at the columns." />)
    expect(container.querySelector('.work-live-caption')).toBeNull()
    expect(container.querySelector('.work-live-title')?.textContent).toBe('Thinking, running')
  })

  it('draws only the newest lines of a long text, so the box stays its size', () => {
    const text = Array.from({ length: 200 }, (_, i) => `line ${i + 1}`).join('\n')
    const { container } = render(<StepLive title="Thinking" caption="Thinking" text={text} />)
    const stream = container.querySelector('.work-live-stream')
    expect(stream?.textContent).toContain('line 200')
    expect(stream?.textContent).not.toContain('line 100\n')
    expect((stream as HTMLElement).dataset.over).toBe('true')
  })
})

describe('FileViewer', () => {
  it('names the file and what it is over its contents, which the keyboard can scroll', () => {
    render(<FileViewer name="app.py" path="/home/user/app.py" meta="Python · 1 line" code={'print("hi")'} language="python" />)
    const head = screen.getByRole('button', { name: /app\.py\s*Python · 1 line/ })
    expect(head.getAttribute('title')).toBe('/home/user/app.py')
    expect(head.getAttribute('aria-expanded')).toBe('true')
    const code = screen.getByRole('region', { name: 'Contents of app.py' })
    expect(code.textContent).toContain('print("hi")')
    expect(code.tabIndex).toBe(0)
    expect(screen.getByRole('button', { name: 'Copy app.py' })).toBeTruthy()
  })

  it('is its header alone when closed, and opens on a click', async () => {
    render(<FileViewer name="app.py" code="x = 1" language="python" defaultOpen={false} />)
    expect(screen.queryByRole('region', { name: 'Contents of app.py' })).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: /^app\.py/ }))
    expect(screen.getByRole('region', { name: 'Contents of app.py' }).textContent).toContain('x = 1')
  })
})
