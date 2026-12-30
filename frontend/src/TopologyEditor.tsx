import { tr } from './i18n.ts'
import React, { useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  Alert,
} from '@avel/ui'
import { Plus, Pencil, Link2, Trash2, Undo2 } from 'lucide-react'
import { networkTopology } from './api'
import { deviceFields, deviceTypes, linked, removeDevice } from './topology'
const newID = () =>
  'device-' +
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
    b.toString(16).padStart(2, '0'),
  ).join('')
export function useTopology(saved, select) {
  const [latest, setLatest] = useState(null)
  const [draft, set] = useState(null)
  const [dialog, open] = useState(null)
  const [busy, wait] = useState(false)
  const [error, fail] = useState('')
  const current =
    latest && (!saved || latest.revision > saved.revision) ? latest : saved
  function cancel() {
    open(null)
    set(null)
    fail('')
  }
  async function save() {
    wait(true)
    try {
      const { pve, ...changes } = draft
      setLatest(await networkTopology(changes))
      cancel()
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  function link(source, target, label = '') {
    set({
      ...draft,
      links: [
        ...draft.links,
        {
          source,
          target,
          label,
        },
      ],
    })
    select(source)
  }
  function change(graph, next) {
    if (next.edges.length > graph.edges.length) {
      const { source, target } = next.edges.at(-1)
      if (source !== target && !linked(graph.edges, source, target))
        link(source, target)
      return
    }
    if (
      next.nodes.length !== graph.nodes.length ||
      next.edges.length !== graph.edges.length
    )
      return
    const positions = {
      ...draft.positions,
    }
    for (const [i, node] of next.nodes.entries()) {
      if (node.position !== graph.nodes[i].position)
        positions[node.id] = {
          x: Math.round(node.position.x),
          y: Math.round(node.position.y),
        }
    }
    set({
      ...draft,
      positions,
    })
  }
  return {
    map: draft || current,
    editing: !!draft,
    begin: () => set(current),
    set,
    change,
    cancel,
    link,
    dialog,
    open,
    busy,
    error,
    save,
    select,
  }
}
export function TopologyEditor({
  editor,
  graph,
  current,
  views,
  active,
  networkID,
}) {
  const { map, editing, open, dialog, busy, error, cancel, save, set, select } =
    editor
  if (!map?.editable || !editing) return null
  const selected = current?.data
  const available =
    graph.edges.length < (graph.nodes.length * (graph.nodes.length - 1)) / 2
  const add = () =>
    open({
      type: 'device',
    })
  return (
    <>
      <div className="topology-tools" inert={busy}>
        <Button variant="secondary" onClick={add}>
          <Plus />
          {tr('Add device')}
        </Button>
        <Button
          variant="secondary"
          disabled={!available}
          onClick={() =>
            open({
              type: 'link',
            })
          }
        >
          <Link2 />
          {tr('Connect')}
        </Button>
        {selected &&
          !selected.manual &&
          !selected.virtual &&
          !selected.gateway &&
          !selected.id.startsWith('docker-') && (
            <Button
              variant="ghost"
              onClick={() =>
                open({
                  type: 'host',
                  device: selected,
                })
              }
            >
              <Pencil /> {tr('Edit type')}
            </Button>
          )}
        {selected?.manual && (
          <>
            <Button
              variant="ghost"
              onClick={() =>
                open({
                  type: 'device',
                  device: selected,
                })
              }
            >
              <Pencil />
              {tr('Edit')}
            </Button>
            <Button
              variant="ghost"
              onClick={() =>
                open({
                  type: 'remove',
                  device: selected,
                })
              }
            >
              <Trash2 />
              {tr('Remove')}
            </Button>
          </>
        )}
        <div className="actions">
          <Button variant="ghost" onClick={cancel}>
            <Undo2 />
            {tr('Cancel')}
          </Button>
          <Button onClick={save}>
            {busy ? tr('Saving…') : tr('Save topology')}
          </Button>
        </div>
      </div>
      <p className="topology-help">
        {networkID &&
          tr(
            'The new devices will be connected to the network selected on the map.',
          ) + ' '}
        {tr('Drag the nodes to align them to the grid.')}{' '}
        {crypto.randomUUID
          ? tr('Join the side points or use Connect.') + ' '
          : tr('Use Connect to join two nodes.') + ' '}
        {tr('The map is shared. Changes do not configure the devices.')}
      </p>
      {error && <Alert tone="danger">{error}</Alert>}
      {dialog && (
        <TopologyDialog
          dialog={dialog}
          views={views}
          active={active}
          graph={graph}
          current={current}
          close={() => open(null)}
          submit={(fields) => {
            const { device, type } = dialog
            const guestIDs = (id) => {
              const ids = {
                ...map.guest_ids,
              }
              const value = fields.get('guest_id')
              if (value) ids[id] = Number(value)
              else delete ids[id]
              return ids
            }
            if (type === 'remove') {
              set(removeDevice(map, device.id))
              select(undefined)
            } else if (type === 'host') {
              const host_kinds = {
                ...map.host_kinds,
              }
              const kind = fields.get('kind')
              if (kind) host_kinds[device.id] = kind
              else delete host_kinds[device.id]
              set({
                ...map,
                host_kinds,
                guest_ids: guestIDs(device.id),
              })
            } else if (type === 'device') {
              const d = {
                id: device?.id || newID(),
                ...deviceFields(fields),
              }
              set({
                ...map,
                guest_ids: guestIDs(d.id),
                links:
                  networkID && !device
                    ? [
                        ...map.links,
                        { source: networkID, target: d.id, label: '' },
                      ]
                    : map.links,
                devices: device
                  ? map.devices.map((n) => (n.id === d.id ? d : n))
                  : [...map.devices, d],
              })
              select(d.id)
            } else {
              const source = fields.get('source'),
                target = fields.get('target'),
                label = fields.get('label').trim()
              if (
                !source ||
                !target ||
                source === target ||
                linked(graph.edges, source, target)
              )
                throw Error(tr('Select two separate nodes not yet connected.'))
              editor.link(source, target, label)
            }
            open(null)
          }}
        />
      )}
    </>
  )
}
function TopologyDialog({
  dialog,
  views,
  active,
  graph,
  current,
  close,
  submit,
}) {
  const { type, device } = dialog
  const [kind, setKind] = useState(
    type === 'host' && !device.customKind
      ? ''
      : device?.originalKind || device?.kind || 'switch',
  )
  const [error, fail] = useState('')
  const choices = (id) =>
    graph.nodes.filter(
      (n) =>
        n.id !== id && ![...n.data.neighbors].some((other) => other.id === id),
    )
  const sources =
    type === 'link'
      ? graph.nodes.filter(
          (n) => n.data.neighbors.size < graph.nodes.length - 1,
        )
      : []
  const [source, choose] = useState(
    () => sources.find((n) => n.id === current?.id)?.id || sources[0]?.id,
  )
  const networks = new Set<string>(views.map((v) => v.cidr))
  if (device?.cidr) networks.add(device.cidr)
  const names = (nodes) =>
    nodes.map((n) => (
      <option key={n.id} value={n.id}>
        {n.label}
        {n.data.address ? ' · ' + n.data.address : ''}
      </option>
    ))
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v) close()
      }}
    >
      <DialogContent>
        <DialogTitle>
          {type === 'host'
            ? tr('Change type of host')
            : type === 'remove'
              ? tr('Remove device')
              : type === 'link'
                ? tr('Connect nodes')
                : device
                  ? tr('Change of the device')
                  : tr('Add device')}
        </DialogTitle>
        <DialogDescription>
          {type === 'host'
            ? tr('Choose how to show') +
              ' ' +
              device.name +
              (' ' + tr('on the map. The data of the agent remain unchanged.'))
            : type === 'remove'
              ? tr('Remove [question]') +
                ' ' +
                device.name +
                (' ' + tr('and all its connections from the map?'))
              : type === 'link'
                ? tr('Choose two visible nodes in the topology.')
                : tr(
                    'You can also insert devices without IP address or agent.',
                  )}
        </DialogDescription>
        <form
          className="topology-form"
          onSubmit={(e) => {
            e.preventDefault()
            try {
              submit(new FormData(e.currentTarget))
            } catch (err) {
              fail(err.message)
            }
          }}
        >
          {(type === 'device' || type === 'host') && (
            <label>
              {type === 'host' ? tr('Type of host') : tr('Type of device')}
              <select
                name="kind"
                value={kind}
                onChange={(e) => setKind(e.target.value)}
              >
                {type === 'host' && (
                  <option value="">{tr('Automatic (inventory)')}</option>
                )}
                {Object.entries(deviceTypes).map(([k, v]) => (
                  <option key={k} value={k}>
                    {v}
                  </option>
                ))}
              </select>
            </label>
          )}
          {(type === 'host' || type === 'device') &&
            (kind === 'vm' || kind === 'lxc') && (
              <label>
                ID {kind.toUpperCase()} {tr('(optional)')}
                <input
                  className="avel-input"
                  name="guest_id"
                  type="number"
                  min="1"
                  max="2147483647"
                  defaultValue={
                    device?.pve ? device.originalGuestId : device?.guestId
                  }
                />
              </label>
            )}
          {type === 'device' && (
            <>
              <label>
                {tr('Name')}
                <input
                  className="avel-input"
                  name="name"
                  required
                  maxLength={80}
                  defaultValue={device?.name}
                  placeholder={tr('LAN switch')}
                />
              </label>
              <label>
                {tr('Optional IP address')}
                <input
                  className="avel-input"
                  name="address"
                  defaultValue={device?.address}
                  placeholder="192.168.1.2"
                />
              </label>
              <label>
                {tr('Network')}
                <select
                  name="cidr"
                  defaultValue={device?.cidr ?? active?.cidr ?? ''}
                >
                  <option value="">{tr('Automatic according to IP')}</option>
                  {[...networks].map((c) => (
                    <option key={c}>{c}</option>
                  ))}
                </select>
              </label>
              <label>
                {tr('Notes')}
                <input
                  className="avel-input"
                  name="notes"
                  maxLength={500}
                  defaultValue={device?.notes}
                />
              </label>
            </>
          )}
          {type === 'link' && (
            <>
              <label>
                {tr('From')}
                <select
                  name="source"
                  value={source}
                  onChange={(e) => choose(e.target.value)}
                >
                  {names(sources)}
                </select>
              </label>
              <label>
                A
                <select key={source} name="target" required>
                  {names(choices(source))}
                </select>
              </label>
              <label>
                {tr('Optional label')}
                <input
                  className="avel-input"
                  name="label"
                  maxLength={80}
                  placeholder={tr('Port 8 · 1 Gbit/s')}
                />
              </label>
            </>
          )}
          {error && <Alert tone="danger">{error}</Alert>}
          <footer>
            <Button type="button" variant="secondary" onClick={close}>
              {tr('Cancel')}
            </Button>
            <Button type="submit">
              {type === 'remove'
                ? tr('Remove')
                : type === 'link'
                  ? tr('Create link')
                  : device
                    ? tr('Apply')
                    : tr('Add')}
            </Button>
          </footer>
        </form>
      </DialogContent>
    </Dialog>
  )
}
