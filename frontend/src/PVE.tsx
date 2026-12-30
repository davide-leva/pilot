import { tr, locale } from './i18n.ts'
import { PowerAccess, VMDetail } from './PVEPower'
import { pveStates } from './pveStatus'
import React, { useEffect, useId, useRef, useState } from 'react'
import { Alert, Badge, Button, FormField, Input } from '@avel/ui'
import {
  Boxes,
  ArrowDownUp,
  ArrowDown,
  ArrowUp,
  ChevronRight,
  Clock3,
  Search,
  Settings2,
  Network,
  HardDrive,
  Monitor,
  Plus,
  RefreshCw,
  Server,
} from 'lucide-react'
import { pveSources, removePVE, savePVE, syncPVE } from './api'
import { Editor } from './Catalog'
import { Artwork } from './Artwork'
import { bytes, percent } from './dockerData'
import { Picker } from './Picker'
import './pve.css'

const kinds = {
  node: [tr('Nodes'), tr('Node'), Server],
  qemu: ['VM', 'VM', Monitor],
  lxc: ['LXC', 'LXC', Boxes],
  storage: ['Storage', 'Storage', HardDrive],
} as const

export function PVEFields({ source }) {
  return (
    <>
      <FormField id="pve-name" label={tr('Origin name')}>
        <Input
          id="pve-name"
          name="name"
          required
          maxLength={100}
          defaultValue={source.name}
          placeholder={tr('Office cluster')}
        />
      </FormField>
      <FormField id="pve-endpoint" label={tr('HTTPS address')}>
        <Input
          id="pve-endpoint"
          name="endpoint"
          type="url"
          required
          readOnly={!!source.id}
          defaultValue={source.endpoint}
          placeholder="https://pve.example.org:8006"
        />
      </FormField>
      <FormField id="pve-token-id" label={tr('API token ID')}>
        <Input
          id="pve-token-id"
          name="token_id"
          required
          autoComplete="off"
          defaultValue={source.token_id}
          placeholder="pilot@pve!inventario"
        />
      </FormField>
      <FormField id="pve-token" label={tr('Token value')}>
        <Input
          id="pve-token"
          name="token"
          type="password"
          autoComplete="new-password"
          required
          maxLength={256}
        />
      </FormField>
      <FormField id="pve-ca" label={tr('Local CA certificate (optional)')}>
        <textarea
          id="pve-ca"
          name="ca_pem"
          className="pve-ca"
          rows={3}
          defaultValue={source.ca_pem}
          placeholder="-----BEGIN CERTIFICATE-----"
          spellCheck={false}
        />
      </FormField>
    </>
  )
}

function Connection({ source, close, refresh }) {
  return (
    <Editor
      title={source.id ? tr('Update access PVE') : tr('Connector Proxmox VE')}
      description={tr(
        'Pilot checks the inventory and saves the token in Secret. VM management uses the same token when enabled.',
      )}
      close={close}
      submitLabel={tr('Verify and save')}
      busyLabel={tr('Checking…')}
      save={async (form) => {
        await savePVE(source, Object.fromEntries(form))
        await refresh()
      }}
    >
      <PVEFields source={source} />
    </Editor>
  )
}

const artwork = {
  node: 'routes',
  qemu: 'pve-vm',
  lxc: 'pve-lxc',
  storage: 'pve-storage',
}
const active = (row) => ['running', 'online', 'available'].includes(row.status)
const nameOf = (row) =>
  row.name ||
  row.storage ||
  (row.vmid ? kinds[row.type][1] + ' ' + row.vmid : row.node)
const statusOf = (row) => pveStates[row.status] || row.status || tr('Unknown')
const ratio = (used, total) =>
  Number.isFinite(used) && total > 0 ? used / total : null
const cpu = (row) => (active(row) ? row.cpu : null)
const memory = (row) => (active(row) ? ratio(row.mem, row.maxmem) : null)

function Summary({ source, type, select }) {
  const id = useId().replaceAll(':', '')
  return (
    <div className="cards pve-cards">
      {Object.entries(kinds).map(([key, [label, , Icon]]) => {
        const rows = source.resources.filter((r) => r.type === key)
        const up = rows.filter(active).length
        const templates = rows.filter((r) => r.template).length
        const description =
          key === 'node'
            ? up + ' online'
            : key === 'storage'
              ? up +
                (up === 1
                  ? ' ' + tr('available')
                  : ' ' + tr('available [plural]'))
              : up + (' ' + tr('running'))
        return (
          <button
            key={key}
            className={'panel pve-' + key}
            aria-label={label + ' · ' + rows.length}
            aria-pressed={type === key}
            onClick={() => select(type === key ? 'all' : key)}
          >
            <Artwork kind={artwork[key]} id={'pve-' + id + key} />
            <span>
              <Icon />
              {key === 'qemu'
                ? tr('Virtual machines')
                : key === 'lxc'
                  ? 'Container LXC'
                  : label}
            </span>
            <strong>{rows.length}</strong>
            <small>
              {description}
              {templates ? ' · ' + templates + ' template' : ''}
            </small>
          </button>
        )
      })}
    </div>
  )
}

function Usage({
  value,
  total,
  used,
}: {
  value: number
  total: React.ReactNode
  used?: number
}) {
  const valid = Number.isFinite(value)
  return (
    <div className="pve-usage">
      {valid ? (
        <>
          <div>
            {Number.isFinite(used) ? bytes(used) : percent(value * 100)}
            {total && <small> / {total}</small>}
          </div>
          <div className="pve-meter">
            <i
              style={{ width: Math.min(100, Math.max(0, value * 100)) + '%' }}
              data-load={
                value >= 0.9 ? 'high' : value >= 0.8 ? 'medium' : undefined
              }
            />
          </div>
        </>
      ) : (
        total || '—'
      )}
    </div>
  )
}

const columns = [
  [tr('Resource'), nameOf],
  [tr('Node'), (r) => r.node],
  [tr('Status'), statusOf],
  ['CPU', cpu],
  ['RAM', memory],
  [tr('Disk'), (r) => r.maxdisk],
] as const
function ResourceTable({ rows, open }) {
  const [sort, order] = useState({ key: 0, dir: 1 })
  const read = columns[sort.key][1]
  const sorted = [...rows].sort((a, b) => {
    const x = read(a),
      y = read(b)
    if (x == null || y == null) return Number(x == null) - Number(y == null)
    return (
      sort.dir *
      (typeof x === 'number'
        ? x - y
        : x.localeCompare(y, locale, { numeric: true }))
    )
  })
  return (
    <div className="pve-list">
      <table>
        <thead>
          <tr>
            {columns.map(([label], key) => {
              const current = sort.key === key
              const Arrow = !current
                ? ArrowDownUp
                : sort.dir === 1
                  ? ArrowUp
                  : ArrowDown
              return (
                <th
                  key={label}
                  aria-sort={
                    !current
                      ? 'none'
                      : sort.dir === 1
                        ? 'ascending'
                        : 'descending'
                  }
                >
                  <button
                    onClick={() => order({ key, dir: current ? -sort.dir : 1 })}
                  >
                    {label}
                    <Arrow />
                  </button>
                </th>
              )
            })}
            <th aria-label={tr('Detail')} />
          </tr>
        </thead>
        <tbody>
          {sorted.map((row) => {
            const [, label, Icon] = kinds[row.type]
            const guest = ['qemu', 'lxc'].includes(row.type)
            const clickable = guest && !row.template
            const name = nameOf(row)
            const storage = row.type === 'storage'
            const tone = active(row)
              ? 'success'
              : ['offline', 'unavailable'].includes(row.status)
                ? 'danger'
                : row.status === 'stopped'
                  ? 'neutral'
                  : 'warning'
            return (
              <tr
                key={row.id}
                className={'pve-row pve-' + row.type}
                data-open={clickable || undefined}
                onClick={clickable ? () => open(row) : undefined}
              >
                <td>
                  <div className="pve-name">
                    <span className="pve-icon">
                      <Icon />
                    </span>
                    <div>
                      <strong>
                        {clickable ? (
                          <button className="name" title={name}>
                            {name}
                          </button>
                        ) : (
                          name
                        )}
                      </strong>
                      <small>
                        {label} {row.vmid}
                        {row.template ? ' · Template' : ''}
                      </small>
                    </div>
                  </div>
                </td>
                <td data-label="Nodo">{row.node}</td>
                <td>
                  <Badge dot tone={tone}>
                    {statusOf(row)}
                  </Badge>
                </td>
                <td data-label="CPU">
                  <Usage
                    value={cpu(row)}
                    total={
                      row.maxcpu
                        ? row.maxcpu + (guest ? ' vCPU' : ' core')
                        : null
                    }
                  />
                </td>
                <td data-label="RAM">
                  <Usage
                    value={memory(row)}
                    used={row.mem}
                    total={row.maxmem ? bytes(row.maxmem) : null}
                  />
                </td>
                <td data-label="Disco">
                  <Usage
                    value={
                      storage || !guest ? ratio(row.disk, row.maxdisk) : null
                    }
                    used={row.disk}
                    total={row.maxdisk ? bytes(row.maxdisk) : null}
                  />
                </td>
                <td>{clickable && <ChevronRight />}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
      {!rows.length && (
        <p className="pve-empty">{tr('No corresponding resource.')}</p>
      )}
    </div>
  )
}

function Inventory({ source, edit, disconnect, refresh }) {
  const [detail, show] = useState(null)
  const [notice, notify] = useState('')
  const [type, select] = useState('all')
  const [query, search] = useState('')
  const [busy, wait] = useState(false)
  const [error, fail] = useState('')
  const [settings, toggle] = useState(false)
  const [status, filter] = useState('')
  const statuses = [
    ...new Set<string>(source.resources.map((r) => r.status).filter(Boolean)),
  ]
  const current = statuses.includes(status) ? status : ''
  const rows = source.resources.filter(
    (row) =>
      (type === 'all' || row.type === type) &&
      (!current || row.status === current) &&
      [row.name, row.node, row.vmid, row.storage]
        .join(' ')
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  )
  async function sync() {
    wait(true)
    fail('')
    try {
      await syncPVE(source.id)
      await refresh()
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  return (
    <div className="pve-source">
      <Summary source={source} type={type} select={select} />
      <section className="panel">
        <div className="toolbar">
          <div className="line">
            <h2>{source.name}</h2>
            <Badge dot tone={source.stale ? 'warning' : 'success'}>
              {source.stale ? tr('Stale data') : tr('Updated')}
            </Badge>
            {!settings && (
              <span className="provider">
                <Server />
                {source.power_enabled
                  ? tr('Active management')
                  : tr('Read-only')}
              </span>
            )}
          </div>
          <div className="actions">
            <Button variant="secondary" disabled={busy} onClick={sync}>
              <RefreshCw className={busy ? 'pve-spin' : ''} />
              {busy ? tr('Syncing…') : tr('Sync')}
            </Button>
            <Button
              variant="secondary"
              aria-expanded={settings}
              onClick={() => toggle(!settings)}
            >
              <Settings2 />
              {tr('Origin')}
            </Button>
          </div>
        </div>
        {settings && (
          <div className="pve-access">
            <div className="plan-row">
              <div>
                <b>{source.endpoint}</b>
                <p>{source.token_id}</p>
              </div>
              <div className="actions">
                <Button variant="secondary" disabled={busy} onClick={edit}>
                  {tr('Update access')}
                </Button>
                <Button variant="ghost" disabled={busy} onClick={disconnect}>
                  {tr('Disconnect')}
                </Button>
              </div>
            </div>
            <PowerAccess source={source} refresh={refresh} />
          </div>
        )}
        {notice && <Alert tone="success">{notice}</Alert>}
        {detail && (
          <VMDetail
            {...detail}
            close={() => show(null)}
            refresh={refresh}
            notify={notify}
          />
        )}
        {(error || source.failure) && (
          <Alert tone="warning">{error || source.failure}</Alert>
        )}
        {source.resources.every((row) => row.type === 'node') && (
          <Alert tone="warning" title={tr('Only the PVE nodes are visible')}>
            {tr(
              'If VMs, LXCs or storage are missing, check token reading permissions and its user in Proxmox. For a separate token, check the PVEAuditor role on the relevant routes and propagation to the resources.',
            )}
          </Alert>
        )}
        <div className="toolbar pve-filter">
          <div className="line">
            <h2>{tr('Inventory')}</h2>
            <button
              className="pve-all"
              aria-pressed={type === 'all'}
              onClick={() => select('all')}
            >
              {tr('All ·')} {source.resources.length}
            </button>
            {type !== 'all' && (
              <span className="line">
                <ChevronRight />
                {kinds[type][0]}
              </span>
            )}
          </div>
          <div className="tools">
            <div className="search">
              <Search />
              <Input
                type="search"
                aria-label={tr('Search in') + ' ' + source.name}
                placeholder={tr('Name, node or VMID')}
                value={query}
                onValueChange={search}
              />
            </div>
            <div className="filter">
              <Picker
                aria-label={tr('Resource status')}
                value={current}
                onValueChange={filter}
                options={[
                  ['', tr('All states')],
                  ...statuses.map((s) => [s, pveStates[s] || s]),
                ]}
              />
            </div>
          </div>
        </div>
        <ResourceTable
          rows={rows}
          open={(vm) => {
            notify('')
            show({ source, vm })
          }}
        />
        <div className="pagination">
          <span>
            {rows.length} {tr('of')} {source.resources.length} {tr('resources')}
          </span>
          <span className="line">
            <Clock3 />
            {tr('Last synchronization ·')}{' '}
            {new Date(source.checked_at).toLocaleString(locale)}
          </span>
        </div>
      </section>
    </div>
  )
}

export function usePVE() {
  const [sources, setSources] = useState(null)
  const [error, fail] = useState('')
  const generation = useRef(0)
  async function refresh() {
    const current = ++generation.current
    try {
      const result = await pveSources()
      if (current === generation.current) {
        setSources(result)
        fail('')
      }
    } catch (e) {
      if (current === generation.current) fail(e.message)
    }
  }
  useEffect(() => {
    refresh()
    const timer = setInterval(refresh, 30000)
    return () => {
      clearInterval(timer)
      generation.current++
    }
  }, [])
  return { sources, error, refresh }
}

export function PVE() {
  const { sources, error, refresh } = usePVE()
  const [editing, edit] = useState(null)
  const [removing, remove] = useState(null)
  return (
    <main className="wrap pve">
      <div className="heading">
        <div>
          <h1>Proxmox VE</h1>
          <p>
            {tr(
              'Nodes, virtual machines, containers and storage · Update every 3 minutes',
            )}
          </p>
        </div>
        {sources && (
          <div className="actions">
            {!!sources.length && (
              <a href="#/network" className="host-link">
                <Network />
                {tr('Topology')}
              </a>
            )}
            <Button onClick={() => edit({})}>
              <Plus />
              {tr('Connector Proxmox VE')}
            </Button>
          </div>
        )}
      </div>
      {error && (
        <Alert tone="warning">
          {error}{' '}
          <button className="host-link" onClick={refresh}>
            {tr('Retry')}
          </button>
        </Alert>
      )}
      {!sources && !error && <p>{tr('Loading inventory…')}</p>}
      {sources?.length === 0 && (
        <section className="panel pve-empty">
          <h2>
            <Server />
            {tr('No connected origin')}
          </h2>
          <p>
            {tr(
              'Connect a cluster node or an autonomous server to see nodes, virtual machines, LXC containers and storage.',
            )}
          </p>
        </section>
      )}
      {sources?.map((source) => (
        <Inventory
          key={source.id}
          source={source}
          refresh={refresh}
          edit={() => edit(source)}
          disconnect={() => remove(source)}
        />
      ))}
      {editing && (
        <Connection
          source={editing}
          close={() => edit(null)}
          refresh={refresh}
        />
      )}
      {removing && (
        <Editor
          title={tr('Disconnect') + ' ' + removing.name}
          description={tr(
            'Pilot will eliminate the token and the local inventory of this origin.',
          )}
          close={() => remove(null)}
          submitLabel={tr('Disconnect source')}
          save={async () => {
            await removePVE(removing)
            await refresh()
          }}
        />
      )}
    </main>
  )
}
