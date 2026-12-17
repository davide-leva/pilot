import { Confirm } from './Overview'
import { Picker } from './Picker'
import React, { useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  Alert,
} from '@avel/ui'
import { Plus, Pencil, Network, Layers } from 'lucide-react'
import { configure, manualNetwork } from './subnets'

function NetworkDialog({ view, nodes, close, save }) {
  const [removing, ask] = useState(false)
  const [error, setError] = useState('')
  function submit(event) {
    event.preventDefault()
    const values = new FormData(event.currentTarget)
    try {
      const ips = Object.fromEntries(
        nodes.map((n) => [n.id, values.get('ip-' + n.id)]),
      )
      save(
        configure(
          {
            ...view?.manual,
            ...manualNetwork(values.get('label'), values.get('cidr'), {
              ...view?.manual?.ips,
              ...ips,
            }),
          },
          values,
        ),
      )
    } catch (err) {
      setError(err.message)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
    >
      <DialogContent>
        <DialogTitle>{view ? 'Personalizza rete' : 'Nuova rete'}</DialogTitle>
        <DialogDescription>
          Queste impostazioni della mappa restano in questo browser. Puoi
          associare altri host indicando i loro indirizzi.
        </DialogDescription>
        <form onSubmit={submit} className="subnet-form">
          <label>
            Nome
            <input
              className="avel-input"
              name="label"
              placeholder="Storage"
              defaultValue={view?.name}
            />
          </label>
          <label>
            Sottorete CIDR
            <input
              className="avel-input"
              name="cidr"
              placeholder="10.0.20.0/24"
              defaultValue={view?.cidr}
              readOnly={!!view}
              required
            />
          </label>
          <details>
            <summary>Parametri di rete</summary>
            <label>
              Tipo
              <Picker
                name="type"
                defaultValue={
                  view?.manual?.type ||
                  (view?.tunnel
                    ? 'VPN'
                    : view?.port?.category === 'docker'
                      ? 'Docker'
                      : 'LAN')
                }
                options={['LAN', 'VLAN', 'VPN', 'Docker', 'VCN', 'WAN'].map(
                  (t) => [t, t],
                )}
              />
            </label>
            {Object.entries({
              gateway: 'Gateway',
              dns: 'DNS separati da virgola',
              vlan: 'VLAN ID',
              mtu: 'MTU',
            }).map(([k, label]) => (
              <label key={k}>
                {label}
                <input
                  className="avel-input"
                  name={k}
                  type={['vlan', 'mtu'].includes(k) ? 'number' : 'text'}
                  min={k === 'vlan' ? 1 : 68}
                  max={k === 'vlan' ? 4094 : 65535}
                  defaultValue={view?.manual?.[k]}
                />
              </label>
            ))}
          </details>
          <strong>Indirizzi aggiuntivi degli host</strong>
          <div>
            {nodes.map((n) => (
              <label key={n.id}>
                {n.label}
                <input
                  name={'ip-' + n.id}
                  className="avel-input"
                  defaultValue={view?.manual?.ips[n.id]}
                  placeholder="IP facoltativo"
                />
              </label>
            ))}
          </div>
          {error && <Alert tone="danger">{error}</Alert>}
          <footer>
            {view?.manual ? (
              <Button variant="ghost" type="button" onClick={() => ask(true)}>
                Rimuovi configurazione locale
              </Button>
            ) : (
              <Button variant="secondary" onClick={close}>
                Annulla
              </Button>
            )}
            <Button type="submit">Salva</Button>
          </footer>
        </form>
        {removing && (
          <Confirm
            title="Rimuovi configurazione locale"
            description={
              'La mappa perderà le personalizzazioni di ' +
              view.name +
              '. La configurazione della rete sull’host resterà invariata.'
            }
            action="Rimuovi"
            close={() => ask(false)}
            run={() => save(null)}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

export function NetworkFilter({
  views,
  active,
  nodes,
  choose,
  update,
  filters,
}) {
  const [editing, edit] = useState()
  return (
    <div className="subnet-toolbar">
      <div className="subnet-list" role="group" aria-label="Reti">
        <button aria-pressed={!active} onClick={() => choose('')}>
          <Layers />
          <span>
            Tutte le reti
            <small>
              {nodes.length} {nodes.length === 1 ? 'nodo' : 'nodi'}
            </small>
          </span>
        </button>
        {views.map((v) => (
          <button
            key={v.key}
            aria-pressed={active === v}
            onClick={() => choose(v.key)}
          >
            <Network />
            <span>
              {v.name}
              <small>
                {v.port
                  ? (v.tunnel
                      ? v.port.technology +
                        ' · ' +
                        v.members.get(v.port.host)[0]
                      : v.port.label + ' · ' + v.port.name) + ' · '
                  : v.name !== v.cidr
                    ? v.cidr + ' · '
                    : ''}
                {v.members.size} {v.members.size === 1 ? 'nodo' : 'nodi'}
              </small>
            </span>
          </button>
        ))}
      </div>
      <div className="line">
        {filters}
        {active && (
          <Button
            variant="secondary"
            aria-label="Personalizza rete"
            title="Personalizza rete"
            onClick={() => edit(active)}
          >
            <Pencil />
          </Button>
        )}
        <Button variant="secondary" onClick={() => edit(null)}>
          <Plus />
          Nuova rete
        </Button>
      </div>
      {editing !== undefined && (
        <NetworkDialog
          nodes={nodes}
          view={editing}
          close={() => edit(undefined)}
          save={(entry) => {
            update(editing, entry)
            edit(undefined)
          }}
        />
      )}
    </div>
  )
}
