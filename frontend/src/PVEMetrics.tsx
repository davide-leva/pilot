import { tr, locale } from './i18n.ts'
import React from 'react'
import { Badge } from '@avel/ui'
import {
  Box,
  ChevronDown,
  Clock3,
  Cpu,
  HardDrive,
  MemoryStick,
  Monitor,
} from 'lucide-react'
import { bytes, percent } from './dockerData'
import { pveStates } from './pveStatus'

const status = (value) => pveStates[value] || value || tr('Unknown')
const ratio = (used, total) =>
  Number.isFinite(used) && total > 0 ? used / total : null
const percentage = (value) =>
  Number.isFinite(value) ? percent(value * 100) : '—'
const progress = (value) => Math.min(100, Math.max(0, (value ?? 0) * 100))
const capacity = (used, total) => bytes(used) + ' / ' + bytes(total)

function State({ value }) {
  const up = ['online', 'running', 'available'].includes(value)
  return (
    <Badge tone={up ? 'success' : 'warning'} dot>
      {status(value)}
    </Badge>
  )
}

function Gauge({ label, Icon, value, detail }) {
  return (
    <div className="pve-gauge">
      <div className="pve-ring">
        <svg viewBox="0 0 100 100" aria-hidden="true">
          <circle cx="50" cy="50" r="44" />
          {value > 0 && (
            <circle
              cx="50"
              cy="50"
              r="44"
              pathLength="100"
              strokeDasharray={progress(value) + ' 100'}
            />
          )}
        </svg>
        <strong>{percentage(value)}</strong>
      </div>
      <b>
        <Icon />
        {label}
      </b>
      <small>{detail}</small>
    </div>
  )
}

function Guests({ guests }) {
  if (!guests.length) return <small>{tr('No VMs or LXC visible.')}</small>
  return (
    <div className="pve-guests">
      <div className="pve-guest-line pve-legend">
        <span>{tr('Guest')}</span>
        <span className="pve-wide">{tr('Resources assigned')}</span>
        <span>CPU</span>
        <span>{tr('RAM in use')}</span>
      </div>
      {guests.map((g) => {
        const running = g.status === 'running'
        const Icon = g.type === 'qemu' ? Monitor : Box
        const kind = g.type === 'qemu' ? 'VM' : 'LXC'
        return (
          <details key={g.vmid}>
            <summary className="pve-guest-line">
              <span className="pve-identity">
                <span
                  className="pve-symbol"
                  role="img"
                  aria-label={status(g.status)}
                  data-status={g.status}
                  title={status(g.status)}
                >
                  <Icon />
                </span>
                <span>
                  <strong title={g.name}>
                    {g.name || kind + ' ' + g.vmid}
                  </strong>
                  <small>
                    {kind} {g.vmid}
                    {!running && ' · ' + status(g.status)}
                  </small>
                </span>
              </span>
              <span className="pve-wide">
                {g.maxcpu ?? '—'} vCPU · {bytes(g.maxmem)} RAM ·{' '}
                {bytes(g.maxdisk)} {tr('disk')}
              </span>
              <span>{running ? percentage(g.cpu) : '—'}</span>
              <span>{running ? bytes(g.mem) : '—'}</span>
              <ChevronDown />
            </summary>
            <div className="pve-allocation">
              <State value={g.status} />
              <b>
                {g.name} · {kind} {g.vmid}
              </b>
              <small>{tr('Resources assigned')}</small>
              <span>
                <Cpu />
                {g.maxcpu ?? '—'} vCPU
              </span>
              <span>
                <MemoryStick />
                {bytes(g.maxmem)} RAM
              </span>
              <span>
                <HardDrive />
                {bytes(g.maxdisk)} {tr('disk')}
              </span>
            </div>
          </details>
        )
      })}
    </div>
  )
}

function Storage({ storage }) {
  if (!storage.length) return <small>{tr('No visible storage.')}</small>
  return (
    <div className="pve-volumes">
      {storage.map((s) => {
        const value = ratio(s.disk, s.maxdisk)
        return (
          <div
            key={s.id}
            className="pve-volume"
            data-level={
              value >= 0.9 ? 'high' : value >= 0.8 ? 'medium' : 'normal'
            }
          >
            <div className="pve-pair">
              <strong>
                <HardDrive />
                {s.storage}
              </strong>
              <State value={s.status} />
            </div>
            <div className="pve-track" aria-hidden="true">
              <i style={{ width: progress(value) + '%' }} />
            </div>
            <div className="pve-pair">
              <small>{capacity(s.disk, s.maxdisk)}</small>
              <b>{percentage(value)}</b>
            </div>
            {value !== null && (
              <small>
                {bytes(Math.max(0, s.maxdisk - s.disk))} {tr('free')}
              </small>
            )}
          </div>
        )
      })}
    </div>
  )
}

export function PVEMetrics({ id, nodes }) {
  if (nodes === null) return <p>{tr('Loading…')}</p>
  if (!nodes)
    return (
      <p>{tr('PVE Inventory not available. Check administrator access.')}</p>
    )
  if (!nodes.length)
    return (
      <a className="host-link" href="#/pve">
        {tr('Connector Proxmox VE')}
      </a>
    )
  return (
    <div className="pve-metrics">
      {nodes.map(
        ({ key, name, origin, host, guests, storage, stale, checked_at }) => (
          <div className="pve-group" key={key}>
            <div className="pve-pair pve-context">
              <strong>
                <span>{origin}</span> / {name}
              </strong>
              {id === 'pveNodes' && <State value={host?.status} />}
              {id === 'pveGuests' && guests.length > 0 && (
                <small>
                  {guests.filter((g) => g.status === 'running').length}{' '}
                  {tr('on')} {guests.length} {tr('running')}
                </small>
              )}
            </div>
            {stale && <Badge tone="warning">{tr('Stale data')}</Badge>}
            {id === 'pveNodes' && (
              <div className="pve-gauges">
                <Gauge
                  label="CPU"
                  Icon={Cpu}
                  value={host?.cpu}
                  detail={
                    host?.maxcpu
                      ? host.maxcpu + (' ' + tr('logical CPUs'))
                      : '—'
                  }
                />
                <Gauge
                  label="RAM"
                  Icon={MemoryStick}
                  value={ratio(host?.mem, host?.maxmem)}
                  detail={capacity(host?.mem, host?.maxmem)}
                />
              </div>
            )}
            {id === 'pveGuests' && <Guests guests={guests} />}
            {id === 'pveStorage' && <Storage storage={storage} />}
            {checked_at && (
              <small className="pve-reading">
                <Clock3 /> {tr('Last reading')}{' '}
                {new Date(checked_at).toLocaleString(locale, {
                  dateStyle: 'short',
                  timeStyle: 'short',
                })}
              </small>
            )}
          </div>
        ),
      )}
    </div>
  )
}
