import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { VISIBLE_HEIGHT_VAR, useVisibleHeight } from './viewport'

class FakeViewport extends EventTarget {
  height = 800
}

const height = () => document.documentElement.style.getPropertyValue(VISIBLE_HEIGHT_VAR)

describe('useVisibleHeight', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('follows the visible height while active and clears it after', () => {
    const vv = new FakeViewport()
    vi.stubGlobal('visualViewport', vv)
    const { unmount } = renderHook(() => useVisibleHeight(true))
    expect(height()).toBe('800px')

    // The keyboard opens.
    vv.height = 460.4
    act(() => {
      vv.dispatchEvent(new Event('resize'))
    })
    expect(height()).toBe('460px')

    unmount()
    expect(height()).toBe('')
  })

  it('sets nothing when inactive', () => {
    vi.stubGlobal('visualViewport', new FakeViewport())
    renderHook(() => useVisibleHeight(false))
    expect(height()).toBe('')
  })
})
