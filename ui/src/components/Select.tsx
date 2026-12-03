import { Select as BS } from '@base-ui/react/select'
import { Check, ChevronDown, ChevronUp } from 'lucide-react'
import { Children, isValidElement, type ComponentPropsWithoutRef, type ReactElement, type ReactNode } from 'react'

interface SelectProps extends Omit<ComponentPropsWithoutRef<typeof BS.Trigger>, 'value' | 'defaultValue' | 'children' | 'className' | 'render'> {
  value: string | number
  onValueChange: (value: string) => void
  /** Sent with the form the select is in, under this name. */
  name?: string
  className?: string
  /** The choices, as `<option value>label</option>` elements. */
  children: ReactNode
}

type OptionElement = ReactElement<{ value?: string | number; disabled?: boolean; children?: ReactNode }>

// An option without a value goes by its text, as in a native select. An
// empty value ("None", "Everyone") is a choice like any other: Base UI keeps
// null, not the empty string, for "nothing chosen".
const valueOf = (o: OptionElement) => String(o.props.value ?? (typeof o.props.children === 'string' ? o.props.children : ''))

/**
 * A dropdown drawn like the text inputs (Base UI Select, the base of
 * shadcn's): a trigger with a chevron opens a list below it, with a check on
 * the chosen option, arrow keys, typeahead and Escape. The choices are
 * written as `<option>` children, as for a native select.
 */
export function Select({ value, onValueChange, name, disabled, className, children, ...trigger }: SelectProps) {
  const options = Children.toArray(children).filter((c): c is OptionElement => isValidElement(c) && c.type === 'option')
  const items = options.map((o) => ({ value: valueOf(o), label: o.props.children }))
  return (
    <BS.Root
      items={items}
      value={String(value)}
      // Base UI sends null on its own when the options change under a chosen value (one leaving the
      // list); the value is the caller's, so that is ignored. A person picks "None" as the empty string.
      onValueChange={(v) => v !== null && onValueChange(v)}
      disabled={disabled}
      name={name}
      modal={false}
    >
      <BS.Trigger className={`input select-trigger${className ? ` ${className}` : ''}`} {...trigger}>
        <BS.Value className="select-value" />
        <BS.Icon className="select-chev">
          <ChevronDown size={16} aria-hidden="true" />
        </BS.Icon>
      </BS.Trigger>
      <BS.Portal>
        <BS.Positioner className="select-pos" alignItemWithTrigger={false} sideOffset={6} collisionPadding={8}>
          <BS.ScrollUpArrow className="select-scroll">
            <ChevronUp size={14} aria-hidden="true" />
          </BS.ScrollUpArrow>
          <BS.Popup className="select-pop">
            <BS.List className="select-list">
              {options.map((o) => (
                <BS.Item key={valueOf(o)} value={valueOf(o)} disabled={o.props.disabled} className="select-item">
                  <BS.ItemText>{o.props.children}</BS.ItemText>
                  <BS.ItemIndicator className="select-check">
                    <Check size={15} aria-hidden="true" />
                  </BS.ItemIndicator>
                </BS.Item>
              ))}
            </BS.List>
          </BS.Popup>
          <BS.ScrollDownArrow className="select-scroll">
            <ChevronDown size={14} aria-hidden="true" />
          </BS.ScrollDownArrow>
        </BS.Positioner>
      </BS.Portal>
    </BS.Root>
  )
}
