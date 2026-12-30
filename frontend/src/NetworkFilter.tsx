import { tr, locale } from './i18n.ts'
import { inView } from './topology'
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
            ...manualNetwork(
              String(values.get('label')),
              String(values.get('cidr')),
              {
                ...view?.manual?.ips,
                ...ips,
              },
            ),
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
        <DialogTitle>
          {view ? tr('Edit network') : tr('New network')}
        </DialogTitle>
        <DialogDescription>
          {tr(
            'These map settings remain in this browser. You can associate other hosts by indicating their addresses.',
          )}
        </DialogDescription>
        <form onSubmit={submit} className="subnet-form">
          <label>
            {tr('Name')}
            <input
              className="avel-input"
              name="label"
              placeholder="Storage"
              defaultValue={view?.name}
            />
          </label>
          <label>
            {tr('CIDR subnet')}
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
            <summary>{tr('Network parameters')}</summary>
            <label>
              {tr('Type')}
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
              dns: tr('DNS separated by comma'),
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
          <strong>{tr('Additional addresses of hosts')}</strong>
          <div>
            {nodes.map((n) => (
              <label key={n.id}>
                {n.label}
                <input
                  name={'ip-' + n.id}
                  className="avel-input"
                  defaultValue={view?.manual?.ips[n.id]}
                  placeholder={tr('Optional IP')}
                />
              </label>
            ))}
          </div>
          {error && <Alert tone="danger">{error}</Alert>}
          <footer>
            {view?.manual ? (
              <Button variant="ghost" type="button" onClick={() => ask(true)}>
                {tr('Remove Local Configuration')}
              </Button>
            ) : (
              <Button variant="secondary" onClick={close}>
                {tr('Cancel')}
              </Button>
            )}
            <Button type="submit">{tr('Save')}</Button>
          </footer>
        </form>
        {removing && (
          <Confirm
            title={tr('Remove Local Configuration')}
            description={
              tr('The map will lose the customizations of') +
              ' ' +
              view.name +
              tr('. The host network configuration will remain unchanged.')
            }
            action={tr('Remove')}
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
  onEditTopology,
  devices = [],
  networks = [],
  networkID,
  infrastructureCount,
}) {
  const count = (v?: { members: { size: number } }) => {
    const n = v
      ? v.members.size + devices.filter((d) => inView(d, v)).length
      : infrastructureCount
    return n + (n === 1 ? ' ' + tr('node') : ' ' + tr('nodes'))
  }
  const [editing, edit] = useState()
  return (
    <div className="subnet-toolbar">
      <div className="subnet-list" role="group" aria-label={tr('Networks')}>
        {networks.map((r) => (
          <button
            key={r.id}
            className="pve-network-tab"
            aria-pressed={networkID === r.id}
            onClick={() => choose(r.id)}
          >
            <Network />
            <span>
              {r.name}
              {r.interface.down ? ' ' + tr('· Inactive') : ''}
              <small>
                {r.origin} · {r.node}
                {r.interface.address ? ' · ' + r.interface.address : ''}
              </small>
            </span>
          </button>
        ))}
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
                {count(v)}
              </small>
            </span>
          </button>
        ))}
        {infrastructureCount !== undefined && (
          <button
            aria-pressed={!active && !networkID}
            onClick={() => choose('infrastructure')}
          >
            <Layers />
            <span>
              {tr('Infrastructure')}
              <small>{count()}</small>
            </span>
          </button>
        )}
      </div>
      <div className="line">
        {filters}
        {active && (
          <Button variant="secondary" onClick={() => edit(active)}>
            <Pencil />
            {tr('Edit network')}
          </Button>
        )}
        <Button variant="secondary" onClick={() => edit(null)}>
          <Plus />
          {tr('New network')}
        </Button>
        {onEditTopology && (
          <Button variant="secondary" onClick={onEditTopology}>
            <Pencil />
            {tr('Edit topology')}
          </Button>
        )}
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
