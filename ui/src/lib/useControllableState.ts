import { useCallback, useRef, useState } from 'react'

interface Options<T> {
  /** The value when the caller controls it; undefined leaves it to this hook. */
  prop?: T
  defaultProp: T
  onChange?: (value: T) => void
}

/**
 * A value the caller may control or leave alone, as a component's `open` and
 * `defaultOpen`. Stands in for Radix's hook of the same name, so no file under
 * src imports from Radix.
 */
export function useControllableState<T>({ prop, defaultProp, onChange }: Options<T>): [T, (value: T) => void] {
  const [own, setOwn] = useState(defaultProp)
  const controlled = prop !== undefined
  const value = controlled ? prop : own
  const changed = useRef(onChange)
  changed.current = onChange
  const set = useCallback(
    (next: T) => {
      if (!controlled) setOwn(next)
      if (next !== value) changed.current?.(next)
    },
    [controlled, value],
  )
  return [value, set]
}
