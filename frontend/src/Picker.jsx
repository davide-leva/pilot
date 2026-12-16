import React from 'react'
import * as Select from '@radix-ui/react-select'
import { Check, ChevronDown, ChevronUp } from 'lucide-react'
import './picker.css'

// Radix reserves "" for an unset value. An empty filter is a selectable option.
const keyFor = (value) => (value === '' ? '__pilot_all__' : String(value))
export function Picker({
  options,
  value,
  defaultValue,
  onValueChange,
  className = '',
  name,
  disabled,
  required,
  ...trigger
}) {
  const controlled = value !== undefined
  const initial = defaultValue ?? options[0]?.[0]
  const selected = controlled ? value : initial
  const valid = options.some(([id]) => String(id) === String(selected))
  return (
    <Select.Root
      name={name}
      disabled={disabled || !options.length}
      required={required}
      value={controlled ? (valid ? keyFor(value) : '') : undefined}
      defaultValue={!controlled && valid ? keyFor(initial) : undefined}
      onValueChange={(v) => onValueChange?.(v === keyFor('') ? '' : v)}
    >
      <Select.Trigger
        {...trigger}
        className={'avel-input pilot-picker ' + className}
      >
        <Select.Value placeholder="Seleziona…" />
        <Select.Icon asChild>
          <ChevronDown className="picker-caret" />
        </Select.Icon>
      </Select.Trigger>
      <Select.Portal>
        <Select.Content
          className="picker-menu"
          position="popper"
          sideOffset={5}
          collisionPadding={10}
          align="start"
        >
          <Select.ScrollUpButton className="picker-scroll">
            <ChevronUp />
          </Select.ScrollUpButton>
          <Select.Viewport className="picker-options">
            {options.map(([id, text]) => (
              <Select.Item
                key={id}
                value={keyFor(id)}
                className="picker-item"
                textValue={String(text)}
              >
                <Select.ItemText>{text}</Select.ItemText>
                <Select.ItemIndicator>
                  <Check />
                </Select.ItemIndicator>
              </Select.Item>
            ))}
          </Select.Viewport>
          <Select.ScrollDownButton className="picker-scroll">
            <ChevronDown />
          </Select.ScrollDownButton>
        </Select.Content>
      </Select.Portal>
    </Select.Root>
  )
}
