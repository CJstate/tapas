import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PromptInputProvider, usePromptInputController } from '@/components/ai-elements/prompt-input'
import { Attachments, VoiceButton, voiceProblem, withFiles } from './ComposerTools'

describe('withFiles', () => {
  it('lists the chosen files after the message, by their place in the home folder', () => {
    expect(withFiles('Chart this', [])).toBe('Chart this')
    expect(withFiles('Chart this', ['data/sales.csv', 'notes.md'])).toBe('Chart this\n\nFiles in my home folder:\n- data/sales.csv\n- notes.md')
  })
})

describe('Attachments', () => {
  it('shows each file by name and folder, with a button to take it back', async () => {
    const onRemove = vi.fn()
    render(<Attachments files={['data/sales.csv']} onRemove={onRemove} />)
    expect(screen.getByText('sales.csv')).toBeTruthy()
    expect(screen.getByText('data')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Remove sales.csv' }))
    expect(onRemove).toHaveBeenCalledWith('data/sales.csv')
  })
})

/** The composer's text, for the voice button to write into. */
function Text() {
  return <output data-testid="text">{usePromptInputController().textInput.value}</output>
}

describe('VoiceButton', () => {
  afterEach(() => {
    delete (window as unknown as Record<string, unknown>).SpeechRecognition
  })

  it('is left out where the browser cannot recognize speech', () => {
    render(
      <PromptInputProvider>
        <VoiceButton />
      </PromptInputProvider>,
    )
    expect(screen.queryByRole('button', { name: 'Speak your message' })).toBeNull()
  })

  it('adds what it heard to the message, and stops on a second press', async () => {
    let made: { onresult: (e: unknown) => void; onend: () => void; stop: () => void } | undefined
    class FakeRecognition {
      continuous = false
      interimResults = false
      lang = ''
      onresult: ((e: unknown) => void) | null = null
      onend: (() => void) | null = null
      onerror: (() => void) | null = null
      constructor() {
        made = this as never
      }
      start() {}
      stop() {
        this.onend?.()
      }
    }
    ;(window as unknown as Record<string, unknown>).SpeechRecognition = FakeRecognition
    render(
      <PromptInputProvider initialInput="Chart">
        <VoiceButton />
        <Text />
      </PromptInputProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Speak your message' }))
    const result = Object.assign([{ transcript: 'sales by month' }], { isFinal: true })
    made!.onresult({ resultIndex: 0, results: [result] })
    expect((await screen.findByTestId('text')).textContent).toBe('Chart sales by month')
    await userEvent.click(screen.getByRole('button', { name: 'Stop listening' }))
    expect(screen.getByRole('button', { name: 'Speak your message' })).toBeTruthy()
  })

  it('says why when the browser blocks the microphone', async () => {
    let made: { onerror: (e: { error: string }) => void } | undefined
    class Blocked {
      continuous = false
      interimResults = false
      lang = ''
      onresult = null
      onend = null
      onerror: ((e: { error: string }) => void) | null = null
      constructor() {
        made = this as never
      }
      start() {}
      stop() {}
    }
    ;(window as unknown as Record<string, unknown>).SpeechRecognition = Blocked
    render(
      <PromptInputProvider>
        <VoiceButton />
      </PromptInputProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Speak your message' }))
    act(() => made!.onerror({ error: 'not-allowed' }))
    expect(screen.getByRole('status').textContent).toBe('The microphone is blocked. Allow it for this site in your browser.')
    expect(screen.getByRole('button', { name: 'Speak your message' })).toBeTruthy()
  })
})

describe('voiceProblem', () => {
  it('says nothing when the person stopped or said nothing', () => {
    expect(voiceProblem('no-speech')).toBeUndefined()
    expect(voiceProblem('aborted')).toBeUndefined()
    expect(voiceProblem('audio-capture')).toBe('No microphone was found.')
  })
})
