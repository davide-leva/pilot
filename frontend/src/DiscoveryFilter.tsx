import { tr } from './i18n.ts'
import React, { useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import { SlidersHorizontal } from 'lucide-react'
import { Picker } from './Picker'
import { categories, defaults } from './discovery'

export function DiscoveryFilter({ ports, filters, apply }) {
  const [draft, set] = useState(null)
  const changed = Object.keys(defaults).some((k) =>
    k === 'overrides'
      ? Object.values(filters.overrides).some(Boolean)
      : filters[k] !== defaults[k],
  )
  function checks(options: Record<string, string>) {
    return Object.entries(options).map(([key, label]) => (
      <label key={key}>
        <input
          type="checkbox"
          checked={draft[key]}
          onChange={(e) => set({ ...draft, [key]: e.target.checked })}
        />
        {label}
      </label>
    ))
  }
  return (
    <>
      <Button variant="secondary" onClick={() => set(filters)}>
        <SlidersHorizontal />
        {tr('Filters')}
        {changed ? ' ' + tr('active [plural]') : ''}
      </Button>
      {draft && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) set(null)
          }}
        >
          <DialogContent>
            <DialogTitle>{tr('Network filters')}</DialogTitle>
            <DialogDescription>
              {tr(
                'The detected networks appear automatically. Preferences remain in this browser.',
              )}
            </DialogDescription>
            <form
              className="network-filters"
              onSubmit={(e) => {
                e.preventDefault()
                apply(draft)
                set(null)
              }}
            >
              <fieldset>
                <legend>{tr('Protocol')}</legend>
                {checks({ ipv4: 'IPv4', ipv6: 'IPv6' })}
              </fieldset>
              <fieldset>
                <legend>{tr('Interfaces')}</legend>
                {checks(categories)}
              </fieldset>
              {checks({ inactive: tr('It also shows inactive interfaces') })}
              <details>
                <summary>
                  {tr('Classification ·')} {ports.length} {tr('interfaces')}
                </summary>
                {ports.map((p) => (
                  <label key={p.key}>
                    <span>
                      {p.label} · {p.name}
                      <small>
                        {p.technology || categories[p.detected]} ·{' '}
                        {p.link_up ? tr('Active [feminine]') : tr('Inactive')}
                      </small>
                    </span>
                    <Picker
                      aria-label={tr('Type of') + ' ' + p.label + ' ' + p.name}
                      value={draft.overrides[p.key] || ''}
                      options={[
                        ['', tr('Automatic [feminine]')],
                        ...Object.entries(categories),
                        ['hidden', tr('Hide')],
                      ]}
                      onValueChange={(v) =>
                        set({
                          ...draft,
                          overrides: { ...draft.overrides, [p.key]: v },
                        })
                      }
                    />
                  </label>
                ))}
              </details>
              <footer>
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => set(defaults)}
                >
                  {tr('Restore')}
                </Button>
                <Button type="submit" disabled={!draft.ipv4 && !draft.ipv6}>
                  {tr('Apply')}
                </Button>
              </footer>
            </form>
          </DialogContent>
        </Dialog>
      )}
    </>
  )
}
