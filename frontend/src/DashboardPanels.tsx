import { tr, locale } from './i18n.ts'
import { PVEMetrics } from './PVEMetrics'
import { MetricChart } from './MetricChart'
import { samples } from './metrics'
import { hostHistory } from './api'
import React, { useEffect, useState } from 'react'
import { Badge } from '@avel/ui'
import {
  Activity,
  CalendarClock,
  ChevronRight,
  Container,
  HardDrive,
  LockKeyhole,
  Network,
  Server,
  Timer,
} from 'lucide-react'
import { availability, day } from './monitor'
import { monitorSnapshot } from './api'
import { bytes, percent } from './dockerData'
import { serviceState, states, validity } from './operations'
export const extraPanels = {
  pveNodes: [tr('PVE nodes'), Server],
  pveGuests: [tr('VMs and LXC PVE'), Container],
  pveStorage: ['Storage PVE', HardDrive],
  cpuHistory: [tr('CPU history'), Activity],
  ramHistory: [tr('Memory history'), Server],
  diskHistory: [tr('Disk history'), HardDrive],
  downHistory: [tr('Network traffic'), Network],
  uptime: [tr('Monitoring'), Activity],
  healthSummary: [tr('Service status'), Activity],
  latency: [tr('Response times'), Timer],
  https: [tr('HTTPS cover'), LockKeyhole],
  expiry: [tr('Certificate expirations'), CalendarClock],
  hostReachability: [tr('Docker host availability'), Server],
  distribution: ['Container per host', Container],
  freeDisk: [tr('Free disk space'), HardDrive],
  inventory: [tr('Network Inventory'), Network],
}
function Panel({
  id,
  href,
  children,
  empty,
}: {
  id: string
  href: string
  children?: React.ReactNode
  empty?: React.ReactNode
}) {
  const [title, Icon] = extraPanels[id]
  return (
    <section className="panel">
      <div className="line">
        <Icon />
        <h2>{title}</h2>
        <a
          className="host-link"
          aria-label={tr('Open') + ' ' + title}
          href={href}
        >
          <ChevronRight />
        </a>
      </div>
      {empty ? <p>{empty}</p> : children}
    </section>
  )
}
function Expiry({ data, certs }) {
  const npm = data.providers?.find((p) => p.kind === 'npm')
  const cached = npm?.status === 'unknown' && npm.counts?.certs != null
  const rows = Array.isArray(certs)
    ? certs
        .filter((c) => validity(c) !== 'unknown')
        .sort((a, b) => Date.parse(a.expires_at) - Date.parse(b.expires_at))
        .slice(0, 6)
    : []
  return (
    <Panel
      id="expiry"
      href="#/resources/certs"
      empty={
        certs === null
          ? tr('Loading…')
          : !certs
            ? tr('Certificate invention not available.')
            : !rows.length
              ? tr('No deadline available.')
              : null
      }
    >
      {cached && <p>{tr('Last inventory available.')}</p>}
      {rows.map((c, i) => {
        const state = validity(c)
        return (
          <a
            className="summary-line"
            key={i}
            href={'#/resources/certs?q=' + encodeURIComponent(c.domain || '')}
          >
            <strong>{c.domain || c.name || tr('Certificate')}</strong>
            <Badge tone={states[state][1]}>
              {state === 'expired'
                ? tr('Expired ·') + ' '
                : state === 'expiring'
                  ? tr('Expiry ·') + ' '
                  : ''}
              {new Date(c.expires_at).toLocaleDateString(locale)}
            </Badge>
          </a>
        )
      })}
    </Panel>
  )
}
function ServiceBreakdown({ id, services }) {
  const groups = new Map()
  for (const s of services || []) {
    const [label, tone] =
      id === 'https'
        ? s.tls
          ? ['HTTPS', 'success']
          : s.tls === false
            ? ['HTTP', 'warning']
            : [tr('Not detected'), 'neutral']
        : serviceState(s)
    const group = groups.get(label) || {
      label,
      tone,
      count: 0,
    }
    group.count++
    groups.set(label, group)
  }
  const rows = [...groups.values()].sort((a, b) => b.count - a.count)
  return (
    <Panel
      id={id}
      href="#/services"
      empty={
        !services
          ? tr('Data not available.')
          : !services.length
            ? tr('No registered service.')
            : null
      }
    >
      <div className="dashboard-breakdown" aria-hidden="true">
        {rows.map((r) => (
          <i
            key={r.label}
            className={r.tone}
            style={{
              flex: r.count,
            }}
          />
        ))}
      </div>
      {rows.map((r) => (
        <div key={r.label} className="summary-line">
          <Badge tone={r.tone} dot>
            {r.label}
          </Badge>
          <strong>
            {r.count} · {percent((100 * r.count) / services.length)}
          </strong>
        </div>
      ))}
    </Panel>
  )
}
function Ranked({ id, items, href, empty }) {
  const max = Math.max(1, ...items.map((r) => r.value))
  return (
    <Panel id={id} href={href} empty={!items.length && empty}>
      {items.slice(0, 6).map((r) => (
        <a key={r.href} className="dashboard-ranked" href={r.href}>
          <strong>{r.name}</strong>
          <span>{r.caption}</span>
          <progress aria-label={r.name} value={r.value} max={r.total || max} />
        </a>
      ))}
    </Panel>
  )
}
const time = new Intl.DateTimeFormat(locale, {
  hour: '2-digit',
  minute: '2-digit',
})
function uptimePercent(value) {
  return value == null
    ? '—'
    : value.toLocaleString(locale, {
        maximumFractionDigits: 3,
      }) + '%'
}
function Uptime({ services, catalog }) {
  const [snapshot, set] = useState(null)
  useEffect(() => {
    if (!catalog?.length) return
    let active = true
    monitorSnapshot().then(
      ({ history }) => {
        if (active)
          set({
            history,
            now: Date.now(),
          })
      },
      () => {
        if (active)
          set({
            failed: true,
          })
      },
    )
    return () => {
      active = false
    }
  }, [catalog])
  const now = snapshot?.now ?? Date.now()
  const from = now - day
  return (
    <Panel
      id="uptime"
      href="#/monitor"
      empty={
        !services
          ? tr('Services not available.')
          : !services.length
            ? tr('No service in the catalog.')
            : !snapshot
              ? tr('Loading monitoring…')
              : null
      }
    >
      <div className="uptime-key">
        <strong>{tr('Last 24 hours')}</strong>
        <span className="good">Online</span>
        <span className="loss">{tr('Interruptions')}</span>
        <span className="down">Offline</span>
        <span>{tr('No data')}</span>
      </div>
      {snapshot?.failed && <p>{tr('Historic not available.')}</p>}
      {services?.map((s) => {
        const [label, tone] = serviceState(s)
        const items = snapshot?.history?.[s.id] || []
        const value = availability(items, from, now + 1)
        return (
          <a className="uptime-row" key={s.id} href={'#/services/' + s.id}>
            <strong>{s.name}</strong>
            <Badge dot tone={tone}>
              {label}
            </Badge>
            <small>
              {s.status?.response_ms != null
                ? s.status.response_ms + ' ms'
                : '—'}
            </small>
            <div
              className="uptime-bars"
              role="img"
              aria-label={tr(
                'Availability for half an hour, from far to the most recent',
              )}
            >
              {Array.from(
                {
                  length: 48,
                },
                (_, i) => {
                  const start = from + (i * day) / 48
                  const end = start + day / 48
                  const v = availability(items, start, end + (i === 47 ? 1 : 0))
                  return (
                    <i
                      key={i}
                      className={
                        v == null
                          ? ''
                          : v === 0
                            ? 'down'
                            : v < 99.99999
                              ? 'loss'
                              : 'good'
                      }
                      title={
                        time.format(start) +
                        ' – ' +
                        time.format(end) +
                        ' · ' +
                        (v == null ? tr('No data') : uptimePercent(v))
                      }
                    />
                  )
                },
              )}
            </div>
            <b>{uptimePercent(value)}</b>
          </a>
        )
      })}
    </Panel>
  )
}
export function ExtraPanel({
  id,
  data,
  services,
  counts,
  hosts,
  rows: visible,
}) {
  if (id.startsWith('pve'))
    return (
      <Panel id={id} href="#/pve">
        <PVEMetrics id={id} nodes={visible} />
      </Panel>
    )
  if (id.endsWith('History'))
    return <HistoryCard id={id} data={data} nodes={visible} />
  if (id === 'uptime')
    return <Uptime services={services} catalog={data.services} />
  if (id === 'expiry') return <Expiry data={data} certs={visible} />
  if (id === 'healthSummary' || id === 'https')
    return <ServiceBreakdown id={id} services={services} />
  if (id === 'inventory') {
    return (
      <Panel id={id} href={'#/settings'}>
        {visible.map(([key, title]) => (
          <a className="summary-line" key={key} href={'#/resources/' + key}>
            <strong>{title}</strong>
            <span>{counts?.[key] ?? data[key]?.length ?? '—'}</span>
            <ChevronRight />
          </a>
        ))}
      </Panel>
    )
  }
  if (id === 'latency') {
    const rows = (services || [])
      .filter(
        (s) =>
          !s.maintenance &&
          s.enabled !== false &&
          Number.isFinite(s.status?.response_ms) &&
          s.status.response_ms >= 0,
      )
      .map((s) => ({
        name: s.name,
        href: '#/services/' + s.id,
        value: s.status.response_ms,
        caption: s.status.response_ms + ' ms',
      }))
      .sort((a, b) => b.value - a.value)
    return (
      <Ranked
        id={id}
        items={rows}
        href="#/services"
        empty={tr('No response time detected.')}
      />
    )
  }
  if (id === 'hostReachability') {
    return (
      <Panel
        id={id}
        href="#/docker"
        empty={
          !visible
            ? tr('Data not available.')
            : !visible.length
              ? tr('No Docker hosts.')
              : null
        }
      >
        {[...(visible || [])]
          .sort(
            (a, b) =>
              Number(!!a.stats?.reachable) - Number(!!b.stats?.reachable),
          )
          .map((h) => (
            <a
              className="summary-line"
              key={h.id}
              href={'#/docker/host/' + h.id}
            >
              <strong>{h.name}</strong>
              <span>{h.ipAddr}</span>
              <Badge
                dot
                tone={
                  h.stats?.reachable == null
                    ? 'neutral'
                    : h.stats.reachable
                      ? 'success'
                      : 'danger'
                }
              >
                {h.stats?.reachable == null
                  ? tr('N/A')
                  : h.stats.reachable
                    ? 'Online'
                    : 'Offline'}
              </Badge>
            </a>
          ))}
      </Panel>
    )
  }
  const disk = id === 'freeDisk'
  const rows = hosts
    .flatMap((h) => {
      const {
        disk_total: total,
        disk_usage: used,
        num_containers: count,
      } = h.stats
      const item = {
        href: '#/docker/host/' + h.id,
        name: h.name,
      }
      if (!disk)
        return Number.isFinite(count)
          ? [
              {
                ...item,
                value: count,
                caption: count + ' container',
              },
            ]
          : []
      if (!(total > 0 && Number.isFinite(used))) return []
      const value = Math.max(0, total - used)
      return [
        {
          ...item,
          value,
          total,
          caption: bytes(value) + ' · ' + percent((100 * value) / total),
        },
      ]
    })
    .sort((a, b) =>
      disk ? a.value / a.total - b.value / b.total : b.value - a.value,
    )
  return (
    <Ranked
      id={id}
      items={rows}
      href="#/docker"
      empty={tr('No measurements available.')}
    />
  )
}
const histories = new WeakMap()
function HistoryCard({ id, data, nodes: visible }) {
  const [chosen, pick] = useState(''),
    [minutes, range] = useState(60),
    [hover, setHover] = useState(null),
    [series, set] = useState<{
      key?: string | number
      points?: ReturnType<typeof samples>
      end?: number
      error?: string
    }>({})
  const [title, icon] = extraPanels[id]
  const nodes = (visible || []).map((h) => ({
    id: String(h.hostNodeId || h.id),
    name: h.name,
  }))
  const node = nodes.find((n) => n.id === chosen) || nodes[0]
  const key = node?.id
  useEffect(() => {
    if (!key) return
    let active = true
    if (!histories.has(data)) histories.set(data, new Map())
    const cache = histories.get(data)
    if (!cache.has(key))
      cache.set(
        key,
        hostHistory(key).then((r) => samples(r, key)),
      )
    cache
      .get(key)
      .then((points) => {
        if (active)
          set({
            key,
            points,
            end: Date.now(),
          })
      })
      .catch((e) => {
        if (active)
          set({
            key,
            error: e.message,
          })
      })
    return () => {
      active = false
    }
  }, [data, key])
  if (!node || key !== series.key || series.error)
    return (
      <Panel
        id={id}
        href="#/network"
        empty={
          !node
            ? tr('No hosts available')
            : key !== series.key
              ? tr('Loading…')
              : series.error
        }
      />
    )
  const end = series.end,
    start = end - minutes * 60000
  return (
    <MetricChart
      title={title}
      icon={icon}
      metric={id.replace('History', '')}
      points={series.points.filter((p) => p.time >= start && p.time <= end)}
      start={start}
      end={end}
      hover={hover}
      setHover={setHover}
      caption={node.name}
      controls={
        <div className="tool-row">
          <select
            aria-label={'Host · ' + title}
            value={key}
            onChange={(e) => {
              pick(e.target.value)
              setHover(null)
            }}
          >
            {nodes.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </select>
          <select
            aria-label={tr('Interval ·') + ' ' + title}
            value={minutes}
            onChange={(e) => {
              range(+e.target.value)
              setHover(null)
            }}
          >
            <option value="15">15 min</option>
            <option value="60">{tr('1 hour')}</option>
            <option value="120">{tr('2 hours')}</option>
          </select>
        </div>
      }
    />
  )
}
