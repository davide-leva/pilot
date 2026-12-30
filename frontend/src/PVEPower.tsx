import { tr, locale } from './i18n.ts'
import React, { useState, useEffect } from 'react'
import {
  Alert,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@avel/ui'
import { Cpu, HardDrive, MemoryStick, Network } from 'lucide-react'
import { Tabs } from './NetworkTools'
import { configurePVEPower, runPVEPower, guestPVE } from './api'
import { Editor } from './Catalog'
import { pveStates } from './pveStatus'
import { bytes, percent } from './dockerData'

export function PowerAccess({ source, refresh }) {
  const [pending, setPending] = useState(null)
  const enabled = source.power_enabled
  return (
    <div className="plan-row pve-power">
      <Badge dot tone={enabled ? 'success' : 'neutral'}>
        {enabled ? tr('Active VM and LXC management') : tr('Read-only')}
      </Badge>
      <Button variant="secondary" onClick={() => setPending(source)}>
        {enabled
          ? tr('Disable Management')
          : tr('Enable VM and LXC management')}
      </Button>
      {pending && (
        <Editor
          title={
            (pending.power_enabled
              ? tr('Disable VM management')
              : tr('VM management')) +
            ' · ' +
            pending.name
          }
          description={
            pending.power_enabled
              ? tr(
                  'Pilot will continue to synchronize inventory with the same token.',
                )
              : tr(
                  'Pilot will check management permissions, including VM.PowerMgmt and VM.Snapshot, of the connected token (',
                ) +
                pending.token_id +
                tr(') without sending commands.')
          }
          close={() => setPending(null)}
          submitLabel={
            pending.power_enabled ? tr('Disable') : tr('Check and enable')
          }
          save={async () => {
            await configurePVEPower(pending, !pending.power_enabled)
            await refresh()
          }}
        />
      )}
    </div>
  )
}

const actions = {
  start: [tr('Start'), tr('Start of the guest.')],
  shutdown: [tr('Shut down'), tr('The services will stop.')],
  reboot: [tr('Restart'), tr('The services will be temporarily unavailable.')],
  maintenance: [
    tr('Maintenance'),
    tr(
      'Pilot will suspend the alerts of the associated services, activate the managed pages, create a snapshot and restart the host. At the end he will check agent and services and close the window.',
    ),
  ],
  snapshot: [tr('Create snapshot'), tr('Save disk status and configuration.')],
  'delete-snapshot': [
    tr('Delete snapshots'),
    tr('The snapshot will be eliminated permanently.'),
  ],
  rollback: [
    tr('Restore'),
    tr(
      'Subsequent changes to the snapshot will be lost, even for other guest services.',
    ),
  ],
  backup: [
    tr('Start backup'),
    tr('Backup in snapshot mode on the chosen storage.'),
  ],
  configure: [tr('Apply changes'), tr('Changes may require a new start.')],
}
const date = (t) => new Date(t * 1000).toLocaleString(locale)
const types = {
  overview: tr('Impact'),
  protection: tr('Protection'),
  settings: tr('Resources'),
  history: tr('History'),
}
function Impact({ impact }) {
  if (!impact?.id)
    return (
      <p>
        {tr('Undeterminable impact. Associates an agent to the guest in')}{' '}
        <a href="#/network">{tr('topology')}</a>.
      </p>
    )
  return (
    <div className="pve-section">
      <strong>
        {impact.host} ·{' '}
        {impact.confirmed
          ? tr('Association confirmed')
          : tr('Correspondence by name')}{' '}
        · {impact.online ? 'Online' : 'Offline'}
      </strong>
      <span>
        {impact.stacks?.length || 0} stack · {impact.containers?.length || 0}{' '}
        {tr('containers ·')} {impact.services?.length || 0}{' '}
        {tr('registered services')}
      </span>
      {!!impact.containers?.length && (
        <details>
          <summary>{tr('Stack and container detected')}</summary>
          <p>{impact.stacks?.join(' · ')}</p>
          <small>{impact.containers.join(', ')}</small>
        </details>
      )}
      {impact.services?.map((s) => (
        <div key={s.id}>
          {s.name} · {s.domain}
          {s.managed ? ' ' + tr('· Managed page') : ''}
        </div>
      ))}
    </div>
  )
}

function History({ samples }) {
  const charts: [
    string,
    (sample: { cpu: number; mem: number; maxmem: number }) => number | null,
  ][] = [
    ['CPU', (s) => s.cpu],
    [
      'RAM',
      (s) => (s.maxmem > 0 && Number.isFinite(s.mem) ? s.mem / s.maxmem : null),
    ],
  ]
  if (!samples?.length)
    return <p>{tr('Historic not available for this range.')}</p>
  return (
    <>
      {charts.map(([name, read]) => {
        const points = samples.map(read)
        const values = points.filter(Number.isFinite)
        if (!values.length)
          return (
            <p key={name}>
              {name} {tr('· Samples not available')}
            </p>
          )
        const avg = values.reduce((a, b) => a + b, 0) / values.length
        const peak = Math.max(...values)
        const suggestion =
          values.length < 12 || values.length < points.length * 0.75
            ? tr('Insufficient samples for an evaluation.')
            : avg > 0.8
              ? tr('Average high usage. Evaluate an increase in capacity.')
              : peak < 0.35
                ? tr(
                    'Peak under 35%. Evaluate a reduction after checking the periodic loads.',
                  )
                : tr('No suggested change.')
        return (
          <div className="pve-section" key={name}>
            <strong>
              {name} {tr('· Average')} {percent(avg * 100)} {tr('· Peak')}{' '}
              {percent(peak * 100)}
            </strong>
            <svg
              className="pve-trend"
              role="img"
              aria-label={tr('Usage') + ' ' + name}
              viewBox={'0 0 ' + points.length + ' 100'}
              preserveAspectRatio="none"
            >
              {points.map(
                (v, i) =>
                  Number.isFinite(v) && (
                    <rect
                      key={i}
                      x={i}
                      y={100 - v * 100}
                      height={Math.max(0.5, v * 100)}
                      width={1}
                    >
                      <title>
                        {date(samples[i].time)} · {percent(v * 100)}
                      </title>
                    </rect>
                  ),
              )}
            </svg>
            <small>
              {date(samples[0].time)} — {date(samples.at(-1).time)} ·{' '}
              {values.length} {tr('samples')}
            </small>
            {suggestion}
          </div>
        )
      })}
    </>
  )
}

function Protection({ data, can, ask, vm }) {
  const [name, set] = useState('')
  const [storage, pick] = useState('')
  const store = storage || data.stores?.[0]
  const last = data.backups?.[0]
  return (
    <>
      <div className="pve-section">
        <strong>
          Backup ·{' '}
          {last
            ? Date.now() / 1000 - last.ctime > 7 * 86400
              ? tr('More than 7 days')
              : tr('Recent copy')
            : tr('No visible copy')}
        </strong>
        {(!data.stores?.length || data.partial) && (
          <small>
            {tr(
              'Limited visibility. Active storage verification and permissions.',
            )}
          </small>
        )}
        {data.backups?.map((b, i) => (
          <div key={i}>
            {date(b.ctime)} · {b.storage} · {bytes(b.size)}
          </div>
        ))}
        {!!store && (
          <div className="actions">
            <select
              aria-label={tr('Backup storage')}
              value={store}
              onChange={(e) => pick(e.target.value)}
            >
              {data.stores.map((s) => (
                <option key={s}>{s}</option>
              ))}
            </select>
            <Button
              disabled={!can('Backup')}
              onClick={() => ask('backup', { storage: store }, store)}
            >
              {tr('Start backup')}
            </Button>
          </div>
        )}
      </div>
      <div className="pve-section">
        <strong>Snapshot</strong>
        <div className="actions">
          <input
            className="avel-input"
            aria-label={tr('Snapshot name')}
            placeholder={tr('Snapshot name')}
            maxLength={40}
            value={name}
            onChange={(e) => set(e.target.value)}
          />
          <Button
            disabled={
              !can('Snapshot') ||
              !/^[a-zA-Z][a-zA-Z0-9_-]{0,39}$/.test(name) ||
              name === 'current'
            }
            onClick={() => ask('snapshot', { snapshot_name: name }, name)}
          >
            {tr('Create snapshot')}
          </Button>
        </div>
        {!data.snapshots?.length && (
          <small>
            {data.snapshots
              ? tr('No snapshots.')
              : tr('Chronology not available.')}
          </small>
        )}
        {data.snapshots?.map((s) => {
          const opt = { snapshot_name: s.name, snapshot_time: s.snaptime }
          return (
            <div className="pve-section" key={s.name}>
              <span>
                {s.name} · {date(s.snaptime)}
                {s.parent ? ' ' + tr('· From') + ' ' + s.parent : ''}
              </span>
              <div className="actions">
                <Button
                  variant="secondary"
                  disabled={
                    !can('Snapshot.Rollback') || vm.status !== 'stopped'
                  }
                  onClick={() => ask('rollback', opt, s.name)}
                >
                  {tr('Restore')}
                </Button>
                <Button
                  variant="ghost"
                  disabled={!can('Snapshot')}
                  onClick={() => ask('delete-snapshot', opt, s.name)}
                >
                  {tr('Delete snapshots')}
                </Button>
              </div>
            </div>
          )
        })}
        {!!data.snapshots?.length && vm.status !== 'stopped' && (
          <small>{tr('To restore, turn off the guest first.')}</small>
        )}
      </div>
    </>
  )
}

function Settings({ settings, can, ask }) {
  const [draft, set] = useState(settings)
  if (!draft?.digest) return <p>{tr('Configuration not available.')}</p>
  const fields = [
    ['cores', tr('Core for sockets'), 'CPU'],
    ['memory', 'RAM (MiB)', 'Memory'],
    ['order', tr('Startup order'), 'Options'],
  ]
  const changed = fields
    .filter(([k]) => draft[k] !== settings[k])
    .map(
      ([k, label]) =>
        label + ' ' + (settings[k] || '—') + ' → ' + (draft[k] || '—'),
    )
  if (draft.onboot !== settings.onboot)
    changed.push(
      tr('Automatic start') +
        ' ' +
        (draft.onboot ? tr('active') : tr('inactive')),
    )
  return (
    <div className="pve-section">
      {fields.map(([k, label, priv]) => (
        <label key={k}>
          {label}
          <input
            type="number"
            min={k === 'order' ? 0 : k === 'memory' ? 16 : 1}
            className="avel-input"
            disabled={!can('Config.' + priv)}
            value={k === 'order' ? draft[k] : draft[k] || ''}
            onChange={(e) =>
              set({
                ...draft,
                [k]: k === 'order' ? e.target.value : Number(e.target.value),
              })
            }
          />
        </label>
      ))}
      <small>
        {draft.sockets || 1} socket ·{' '}
        {draft.cores
          ? draft.cores * (draft.sockets || 1) + ' vCPU'
          : tr('Default CPU limit')}
      </small>
      <label>
        <input
          type="checkbox"
          checked={draft.onboot}
          disabled={!can('Config.Options')}
          onChange={(e) => set({ ...draft, onboot: e.target.checked })}
        />{' '}
        {tr('Automatic start with knot')}
      </label>
      <Button
        disabled={
          !changed.length ||
          (draft.memory !== settings.memory && draft.memory < 16) ||
          (draft.cores !== settings.cores && draft.cores < 1)
        }
        onClick={() => ask('configure', { config: draft }, changed.join(' · '))}
      >
        {tr('Apply changes')}
      </Button>
    </div>
  )
}

export function VMDetail({ source, vm, close, refresh, notify }) {
  const [pending, set] = useState(null),
    [busy, wait] = useState(false),
    [error, fail] = useState('')
  const [tab, select] = useState('overview'),
    [period, range] = useState('day'),
    [data, load] = useState(null)
  useEffect(() => {
    let active = true
    load(null)
    guestPVE(source, vm, period).then(
      (d) => {
        if (active) load(d)
      },
      (e) => {
        if (active) fail(e.message)
      },
    )
    return () => {
      active = false
    }
  }, [source, vm, period])
  const name = vm.name || (vm.type === 'lxc' ? 'LXC ' : 'VM ') + vm.vmid
  const available =
    vm.status === 'running'
      ? ['shutdown', 'reboot']
      : vm.status === 'stopped'
        ? ['start']
        : []
  const reason = source.stale
    ? tr('An obsolete invention. Synchronizes before continuing.')
    : !source.power_enabled
      ? tr('Enable VM and LXC management on this source to send commands.')
      : !available.length
        ? tr('Not compatible with the controls.')
        : ''
  const can = (priv) => !reason && !!data?.privileges?.['VM.' + priv]
  const ask = (action, options = {}, note = '') =>
    set({ action, options, note })
  const impact = data?.impact
  async function submit() {
    if (!pending || busy || reason) return
    wait(true)
    try {
      await runPVEPower(source, vm, pending.action, pending.options)
      notify(
        actions[pending.action][0] +
          ' · ' +
          name +
          (' ' + tr('· Operation completed by Proxmox.')),
      )
      close()
    } catch (e) {
      fail(
        e.name === 'TimeoutError' || e.name === 'TypeError'
          ? tr('Response not received. Check Tasks before retrying.')
          : e.message,
      )
    } finally {
      wait(false)
      await refresh()
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) close()
      }}
    >
      <DialogContent className="pilot-drawer pve-drawer">
        <DialogTitle>
          {pending ? actions[pending.action][0] + ' · ' + name : name}
        </DialogTitle>
        <DialogDescription>
          {source.name} {tr('· Node')} {vm.node} · VMID {vm.vmid}
        </DialogDescription>
        <div className="pve-vm">
          <div className="plan-row">
            <strong>
              {vm.type === 'lxc' ? 'Container LXC' : tr('Virtual machine')}
            </strong>
            <Badge dot tone={vm.status === 'running' ? 'success' : 'neutral'}>
              {pveStates[vm.status] || vm.status}
            </Badge>
          </div>
          <div className="pve-specs">
            <div>
              <small>
                <Cpu />
                vCPU
              </small>
              <strong>{vm.maxcpu ?? '—'}</strong>
            </div>
            <div>
              <small>
                <MemoryStick />
                RAM
              </small>
              <strong>{bytes(vm.maxmem)}</strong>
            </div>
            <div>
              <small>
                <HardDrive />
                {tr('Disk')}
              </small>
              <strong>{bytes(vm.maxdisk)}</strong>
            </div>
          </div>
          {error ? (
            <>
              <Alert tone="danger">{error}</Alert>
              <Button onClick={close}>{tr('Close')}</Button>
            </>
          ) : busy ? (
            <p>
              {tr(
                'I wait for the outcome from Proxmox… You can follow it in Activities.',
              )}
            </p>
          ) : pending ? (
            <>
              <Alert tone="warning">
                {actions[pending.action][1]} {pending.note}
              </Alert>
              <Impact impact={impact} />
              <footer>
                <Button variant="secondary" onClick={() => set(null)}>
                  {tr('Cancel')}
                </Button>
                <Button onClick={submit}>
                  {tr('Confirm ·')} {actions[pending.action][0]}
                </Button>
              </footer>
            </>
          ) : (
            <>
              <Tabs value={tab} select={select} items={types} />
              {reason && <small>{reason}</small>}
              {tab === 'history' && (
                <select
                  aria-label={tr('Historical period')}
                  value={period}
                  onChange={(e) => range(e.target.value)}
                >
                  {Object.entries({
                    hour: tr('Last hour'),
                    day: tr('Last 24 hours'),
                    week: tr('Last week'),
                    month: tr('Last month'),
                  }).map(([v, t]) => (
                    <option key={v} value={v}>
                      {t}
                    </option>
                  ))}
                </select>
              )}
              {!data ? (
                <p>{tr('Loading…')}</p>
              ) : (
                <>
                  {tab === 'overview' && (
                    <>
                      <Impact impact={impact} />
                      {vm.interfaces?.map((n) => (
                        <small className="pve-interface" key={n.name}>
                          <Network />
                          {n.name} · {n.bridge || tr('Isolated')}{' '}
                          {n.vlan && '· VLAN ' + n.vlan} {n.address} {n.mac}
                        </small>
                      ))}
                      {!reason && (
                        <>
                          <footer>
                            {available.map((k) => (
                              <Button
                                variant="secondary"
                                key={k}
                                disabled={!can('PowerMgmt')}
                                onClick={() => ask(k)}
                              >
                                {actions[k][0]}
                              </Button>
                            ))}
                            {vm.status === 'running' && (
                              <Button
                                disabled={
                                  !can('PowerMgmt') ||
                                  !can('Snapshot') ||
                                  !impact?.confirmed ||
                                  !impact.online
                                }
                                onClick={() =>
                                  ask('maintenance', {
                                    host_id: impact.id,
                                    service_ids: (impact.services || []).map(
                                      (s) => s.id,
                                    ),
                                  })
                                }
                              >
                                {tr('Maintenance')}
                              </Button>
                            )}
                          </footer>
                          {vm.status === 'running' && (
                            <small>
                              {tr(
                                'Maintenance requires an associate agent manually and online, VM.PowerMgmt and VM.Snapshot.',
                              )}
                            </small>
                          )}
                        </>
                      )}
                    </>
                  )}
                  {tab === 'protection' && (
                    <Protection vm={vm} data={data} can={can} ask={ask} />
                  )}
                  {tab === 'settings' && (
                    <Settings settings={data.settings} can={can} ask={ask} />
                  )}
                  {tab === 'history' && <History samples={data.samples} />}
                  {!reason && tab !== 'history' && (
                    <small>
                      {tr(
                        'The actions depend on token permissions on this guest.',
                      )}
                    </small>
                  )}
                </>
              )}
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
