import React from 'react'
import { Picker as AvelPicker } from '@avel/ui'

// Pilot uses [id, label] pairs and numeric host IDs. Keep empty filters selectable.
export function Picker({
  options,
  value,
  defaultValue,
  className = '',
  'aria-label': label,
  ...props
}) {
  return (
    <AvelPicker
      {...props}
      label={label}
      className={'pilot-picker ' + className}
      options={options.map(([id, text]) => ({
        value: String(id),
        label: String(text),
      }))}
      value={value === undefined ? undefined : String(value)}
      defaultValue={defaultValue == null ? undefined : String(defaultValue)}
    />
  )
}
