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
  function checks(options) {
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
        Filtri{changed ? ' attivi' : ''}
      </Button>
      {draft && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) set(null)
          }}
        >
          <DialogContent>
            <DialogTitle>Filtri di rete</DialogTitle>
            <DialogDescription>
              Le reti rilevate appaiono automaticamente. Le preferenze restano
              in questo browser.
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
                <legend>Protocollo</legend>
                {checks({ ipv4: 'IPv4', ipv6: 'IPv6' })}
              </fieldset>
              <fieldset>
                <legend>Interfacce</legend>
                {checks(categories)}
              </fieldset>
              {checks({ inactive: 'Mostra anche le interfacce inattive' })}
              <details>
                <summary>Classificazione · {ports.length} interfacce</summary>
                {ports.map((p) => (
                  <label key={p.key}>
                    <span>
                      {p.label} · {p.name}
                      <small>
                        {p.technology || categories[p.detected]} ·{' '}
                        {p.link_up ? 'Attiva' : 'Inattiva'}
                      </small>
                    </span>
                    <Picker
                      aria-label={'Tipo di ' + p.label + ' ' + p.name}
                      value={draft.overrides[p.key] || ''}
                      options={[
                        ['', 'Automatica'],
                        ...Object.entries(categories),
                        ['hidden', 'Nascondi'],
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
                  Ripristina
                </Button>
                <Button type="submit" disabled={!draft.ipv4 && !draft.ipv6}>
                  Applica
                </Button>
              </footer>
            </form>
          </DialogContent>
        </Dialog>
      )}
    </>
  )
}
