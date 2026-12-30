import { tr, locale } from './i18n.ts'
import { Picker } from './Picker'
import React, { useState, useEffect } from 'react'
import { Badge, Alert } from '@avel/ui'
import {
  ArrowDownUp,
  ArrowDownLeft,
  ArrowUpRight,
  Timer,
  Unplug,
  Cable,
} from 'lucide-react'
import { hostHistory } from './api'
import { samples } from './metrics'
import { MetricChart } from './MetricChart'
import ipaddr from 'ipaddr.js'

export function Tabs({ items, value, select }) {
  return (
    <div className="p-tabs">
      {Object.entries<string>(items).map(([id, title]) => (
        <button key={id} aria-pressed={id === value} onClick={() => select(id)}>
          {title}
        </button>
      ))}
    </div>
  )
}
function portsOf(node, view, data) {
  const snapshot = (data.interfaces || [])
    .filter((s) => String(s.node_id) === node.id)
    .sort((a, b) => Date.parse(b.collected_at) - Date.parse(a.collected_at))[0]
  const ports = snapshot?.metrics?.network?.interfaces || []
  return (view.members.get(node.id) || []).map((ip) => ({
    node,
    ip,

    port:
      view.port?.host === node.id
        ? view.port
        : ports.find((p) =>
            p.addrs?.some((a) => {
              const raw = a.split('/')[0]
              return ipaddr.isValid(raw) && ipaddr.parse(raw).toString() === ip
            }),
          ),
  }))
}
function Traffic({ ports, updated }) {
  const options = ports.filter((p) => p.port)
  const [index, pick] = useState(() =>
      Math.max(
        0,
        options.findIndex((p) => p.node.data.envs.length),
      ),
    ),
    [points, set] = useState([]),
    [hover, setHover] = useState(null),
    [error, fail] = useState('')
  const [minutes, range] = useState('60')
  const target = options[index] || options[0],
    id = target?.node.id,
    name = target?.port.name
  useEffect(() => {
    let active = true
    set([])
    fail('')
    setHover(null)
    if (id)
      hostHistory(id)
        .then((history) => {
          if (active)
            set(
              samples(
                history.map((s) => ({
                  ...s,
                  metrics: {
                    ...s.metrics,
                    network: {
                      ...s.metrics?.network,
                      interfaces: [{ name, physical: true }],
                    },
                  },
                })),
                id,
              ),
            )
        })
        .catch((e) => {
          if (active) fail(e.message)
        })
    return () => {
      active = false
    }
  }, [id, name, ports[0]?.node, updated])
  if (!target)
    return <p>{tr('No interface detected by agents for this network.')}</p>
  const end = points.at(-1)?.time || Date.now()
  const latest = points
    .at(-1)
    ?.metrics?.network?.io?.find((p) => p.name === name)
  const start =
    minutes === 'all'
      ? Math.min(points[0]?.time || end, end - 60000)
      : end - Number(minutes) * 60000
  const visible = points.filter((p) => p.time >= start)
  function rate(v) {
    return Number.isFinite(v)
      ? v.toLocaleString(locale, { maximumFractionDigits: 2 }) + ' Mb/s'
      : '—'
  }
  const peak = (k) =>
    rate(Math.max(...visible.map((p) => p[k]).filter(Number.isFinite)))
  const current = visible[hover] || visible.at(-1)
  return (
    <section className="traffic panel">
      <div className="traffic-top">
        <div className="line">
          <span className="rule-icon">
            <Cable />
          </span>
          <div>
            <h2>{tr('Network traffic')}</h2>
            <small>
              {target.ip} · {target.port.name}
            </small>
          </div>
        </div>
        <Picker
          className="p-select"
          aria-label={tr('Interface')}
          value={options.indexOf(target)}
          onValueChange={(v) => pick(+v)}
          options={options.map(({ node, ip, port }, i) => [
            i,
            node.label + ' · ' + port.name + ' · ' + ip,
          ])}
        />
      </div>
      {error && <Alert tone="warning">{error}</Alert>}
      <div className="traffic-values">
        {[
          [
            ArrowDownLeft,
            tr('Ingress'),
            rate(current?.down),
            tr('Peak') + ' ' + peak('down'),
          ],
          [
            ArrowUpRight,
            tr('Exit'),
            rate(current?.up),
            tr('Peak') + ' ' + peak('up'),
          ],
          [
            Timer,
            tr('Latency'),
            latest?.latency_ms != null ? latest.latency_ms + ' ms' : '—',
            tr('Last reading'),
          ],
          [
            Unplug,
            tr('Discarded packages'),
            Number.isFinite(latest?.drop_in) &&
            Number.isFinite(latest?.drop_out)
              ? latest.drop_in + latest.drop_out
              : '—',
            '↓ ' +
              (latest?.drop_in ?? '—') +
              ' · ↑ ' +
              (latest?.drop_out ?? '—'),
          ],
        ].map(([Icon, label, value, caption]) => (
          <div key={label}>
            <span className="line">
              <Icon />
              {label}
            </span>
            <strong>{value}</strong>
            <small>{caption}</small>
          </div>
        ))}
      </div>
      <div className="traffic-top">
        <div className="traffic-key">
          <span>{tr('Ingress')}</span>
          <span>{tr('Exit')}</span>
          <small>
            {current && new Date(current.time).toLocaleTimeString(locale)}
          </small>
        </div>
        <Tabs
          value={minutes}
          items={{ 15: '15 min', 60: tr('1 hour'), all: tr('All') }}
          select={(v) => {
            range(v)
            setHover(null)
          }}
        />
      </div>
      <MetricChart
        title={tr('Interface Traffic')}
        icon={ArrowDownUp}
        metric="down"
        points={visible}
        start={start}
        end={end}
        hover={hover}
        setHover={setHover}
        compact
      />
    </section>
  )
}
export function NetworkTools({ tab, view, nodes, data }) {
  if (!view) return <p>{tr('Select or create a network to continue.')}</p>
  const ports = nodes.flatMap((node) => portsOf(node, view, data))
  if (tab === 'traffic')
    return <Traffic ports={ports} updated={data.interfaces} />
  return (
    <section className="panel p-card">
      <h2>
        {tr('Interfaces and addresses ·')} {ports.length}
      </h2>
      {ports.map(({ node, ip, port }) => (
        <div className="p-row" key={node.id + ip}>
          <a className="host-link" href={'#/network/host/' + node.id}>
            {node.label}
          </a>
          <code>{ip}</code>
          <span>
            {port?.name || tr('Manual or inventory')}{' '}
            {port?.technology
              ? '· ' + port.technology
              : port?.physical
                ? tr('· Physical')
                : port?.physical === false
                  ? tr('· Virtual')
                  : ''}
          </span>
          <span>{port?.hardware_addr || '—'}</span>
          <span>MTU {port?.mtu || '—'}</span>
          <Badge tone={port?.link_up ? 'success' : 'neutral'}>
            {port?.link_up == null
              ? tr('N/A')
              : port.link_up
                ? tr('Active [feminine]')
                : tr('Inactive')}
          </Badge>
        </div>
      ))}
    </section>
  )
}
