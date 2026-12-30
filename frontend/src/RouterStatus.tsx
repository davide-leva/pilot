import { tr, locale } from './i18n.ts'
import { isFritz, routerName } from './router'
import { RuleActions, RuleEditor, NatRules } from './RouterRules'
import React, { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input } from '@avel/ui'
import {
  RadioTower,
  Network,
  ArrowDownUp,
  RefreshCw,
  Wifi,
  Cable,
  Settings,
} from 'lucide-react'
import { RouterIcon } from './RouterForm'
import { routerStatus } from './api'
import { bytes } from './dockerData'
import './router.css'

const links = {
  wifi: 'Wi-Fi',
  wired: 'Ethernet',
  host_2g: tr('Wi-Fi 2.4 GHz'),
  host_5g: 'Wi-Fi 5 GHz',
  guest_2g: tr('Guests 2,4 GHz'),
  guest_5g: tr('Guests 5 GHz'),
}
const enabled = (value) =>
  value == null ? '—' : value ? tr('Active') : tr('Disabled')
const unit = (value, suffix) => (value == null ? '—' : value + ' ' + suffix)
const rate = (value) =>
  value == null
    ? '—'
    : ((value * 8) / 1e6).toLocaleString(locale, {
        maximumFractionDigits: 2,
      }) + ' Mbit/s'
const mac = (row) => row.mac?.replace(/[:-]/g, '').toLowerCase()
const ip = (value) => (value && value !== '0.0.0.0' ? value : null)

function reservationHosts(data, nodes) {
  const reserved = new Set(data.reservations.map(mac))
  const hosts = new Map()
  // Prefer a live address, but keep a useful name from the DHCP lease.
  for (const row of [
    ...(data.leases || []),
    ...(data.network?.devices || []),
  ]) {
    const key = mac(row)
    if (!/^[0-9a-f]{12}$/.test(key) || reserved.has(key)) continue
    const address = ip(row.ip) || hosts.get(key)?.ip || ''
    const label = row.name?.trim()
    const name =
      label && !/^(unknown|senza nome)$/i.test(label)
        ? label
        : hosts.get(key)?.name ||
          (address && nodes.find((n) => n.data.address === address)?.data.name)
    hosts.set(key, {
      name,
      ip: address,
      mac: key.match(/../g).join(':').toUpperCase(),
    })
  }
  return [...hosts.values()]
    .filter((h) => h.name)
    .sort(
      (a, b) =>
        a.name.localeCompare(b.name, locale, { numeric: true }) ||
        a.ip.localeCompare(b.ip, locale, { numeric: true }),
    )
}

function Metric({ icon: Icon, title, value, rows }) {
  return (
    <section className="panel router-metric">
      <h3>
        <Icon />
        {title}
      </h3>
      <strong>{value || '—'}</strong>
      <dl>
        {rows.map(([key, v]) => (
          <div key={key}>
            <dt>{key}</dt>
            <dd>{v || '—'}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

function Clients({ data, nodes, open, disabled, readOnly }) {
  const [view, choose] = useState('devices')
  const [search, filter] = useState('')
  const { network, leases, reservations } = data
  const devices = network?.devices
  const groups = readOnly ? { devices } : { devices, leases, reservations }
  const names = {
    devices: tr('Connected [plural]'),
    leases: tr('DHCP leases'),
    reservations: tr('Reservations'),
  }
  const index = (
    rows: {
      mac?: string
      name?: string
      ip?: string
      link?: string
      enabled?: boolean
    }[],
  ) =>
    new Map(
      (rows || []).filter((row) => mac(row)).map((row) => [mac(row), row]),
    )
  const online = index(devices),
    assigned = index(leases),
    reserved = index(reservations)
  const rows = groups[view]
    ?.map((row) => {
      const live = online.get(mac(row))
      const name =
        row.name ||
        live?.name ||
        assigned.get(mac(row))?.name ||
        reserved.get(mac(row))?.name ||
        tr('No name')
      const host =
        live &&
        live.ip === row.ip &&
        ip(row.ip) &&
        nodes.find(
          (n) =>
            n.data.address === row.ip &&
            ['host', 'vm', 'docker'].includes(n.data.kind),
        )
      return { ...row, name, host, link: live?.link }
    })
    .filter((row) =>
      [row.name, row.ip, row.mac, links[row.link]]
        .join(' ')
        .toLowerCase()
        .includes(search.trim().toLowerCase()),
    )
    .sort((a, b) => a.ip.localeCompare(b.ip, locale, { numeric: true }))
  return (
    <section className="panel router-clients">
      <div className="router-toolbar">
        <h3>{tr('Devices')}</h3>
        {!readOnly && (
          <Button
            variant="secondary"
            disabled={disabled || !reservations}
            onClick={() => open('reservations', 'add', {})}
          >
            {tr('Book IP')}
          </Button>
        )}
        <Input
          type="search"
          aria-label={tr('Search for device')}
          placeholder={tr('Search for name, IP or MAC')}
          value={search}
          onValueChange={filter}
        />
      </div>
      <div className="p-tabs">
        {Object.keys(groups).map((k) => (
          <button key={k} aria-pressed={view === k} onClick={() => choose(k)}>
            {names[k]} · {groups[k]?.length ?? '—'}
          </button>
        ))}
      </div>
      {!rows ? (
        <p>{tr('Data not available from the router.')}</p>
      ) : !rows.length ? (
        <p>{search ? tr('No results.') : tr('No device on this list.')}</p>
      ) : (
        <div className="router-list">
          <table>
            <thead>
              <tr>
                <th>{tr('Name')}</th>
                <th>{tr('IP address')}</th>
                <th>MAC</th>
                <th>{tr('Connection')}</th>
                {!readOnly && (
                  <>
                    <th>
                      {view === 'leases'
                        ? tr('Residual time')
                        : tr('Reservation DHCP')}
                    </th>
                    <th>{tr('Actions')}</th>
                  </>
                )}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, i) => {
                const entry = reserved.get(mac(row))
                const active = online.get(mac(row))
                return (
                  <tr key={i}>
                    <td>
                      {row.host ? (
                        <a
                          className="host-link"
                          href={'#/network/host/' + row.host.id}
                        >
                          {row.name}
                        </a>
                      ) : (
                        row.name
                      )}
                    </td>
                    <td>{row.ip}</td>
                    <td>{row.mac}</td>
                    <td>
                      <span>
                        {row.link === 'wired' ? (
                          <Cable />
                        ) : links[row.link] ? (
                          <Wifi />
                        ) : null}
                        {links[row.link] || '—'}
                      </span>
                    </td>
                    {!readOnly && (
                      <>
                        <td>
                          {view === 'leases'
                            ? row.lease === 'Permanent'
                              ? tr('Permanent')
                              : row.lease
                            : entry
                              ? entry.enabled
                                ? entry.ip
                                : tr('Disabled [feminine]')
                              : '—'}
                          {entry?.enabled &&
                            active &&
                            active.ip !== entry.ip && (
                              <small>
                                {tr('Waiting for renewal · current IP')}{' '}
                                {active.ip}
                              </small>
                            )}
                        </td>
                        <td>
                          {entry ? (
                            <RuleActions
                              row={entry}
                              kind="reservations"
                              open={open}
                              disabled={disabled}
                            />
                          ) : (
                            <Button
                              variant="ghost"
                              disabled={disabled || !reservations}
                              onClick={() =>
                                open('reservations', 'add', {
                                  mac: row.mac,
                                  ip: row.ip,
                                })
                              }
                            >
                              {tr('Book IP')}
                            </Button>
                          )}
                        </td>
                      </>
                    )}
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

export function RouterStatus({ nodes }) {
  const [status, set] = useState(null)
  const [draft, edit] = useState(null)
  const [notice, notify] = useState('')
  function open(kind, action, row) {
    notify('')
    edit({
      kind,
      action,
      row,
      checked_at: snapshot.checked_at,
      hosts:
        kind === 'reservations' && action === 'add' && !row.mac
          ? reservationHosts(data, nodes)
          : [],
      fritz: isFritz(router),
      natRules: data.nat || [],
    })
  }
  function saved(next, message) {
    seq.current++
    set(next)
    fail('')
    notify(message)
    edit(null)
  }
  const [error, fail] = useState('')
  const [busy, wait] = useState(false)
  const seq = useRef(0)
  const refreshing = useRef(false)
  async function load(force = false) {
    const n = ++seq.current
    if (force) {
      refreshing.current = true
      wait(true)
    }
    try {
      const result = await routerStatus(force)
      if (seq.current === n) {
        set(result)
        fail('')
      }
    } catch (e) {
      if (seq.current === n) fail(e.message)
    } finally {
      if (force) {
        refreshing.current = false
        wait(false)
      }
    }
  }
  useEffect(() => {
    load()
    const timer = setInterval(() => {
      if (!refreshing.current && !document.hidden) load()
    }, 15000)
    return () => clearInterval(timer)
  }, [])
  const { router, snapshot } = status || {}
  const data = snapshot?.data
  const { mobile, network, ipv4 } = data || {}
  const stale =
    snapshot && Date.now() - Date.parse(snapshot.checked_at) > 240000
  return (
    <div className="router-view">
      {draft && (
        <RuleEditor draft={draft} saved={saved} close={() => edit(null)} />
      )}
      {notice && <Alert tone="success">{notice}</Alert>}
      {error && <Alert tone="danger">{error}</Alert>}
      {!status ? (
        !error && <p>{tr('Loading router…')}</p>
      ) : !router ? (
        <section className="panel router-toolbar">
          <strong>{tr('No connected router')}</strong>
          <a className="host-link" href="#/settings/router">
            {tr('Connect router')}
          </a>
        </section>
      ) : (
        <>
          <section className="panel router-toolbar">
            <RouterIcon router={router} />
            <div>
              <h2>{routerName(router)}</h2>
              <small>
                {[
                  router.url,
                  isFritz(router) ? 'TR-064' : router.hardware,
                  router.firmware && 'Firmware ' + router.firmware,
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </small>
            </div>
            <div className="router-tools">
              {data?.nat && (
                <Button
                  variant="ghost"
                  onClick={() => document.getElementById('router-nat')?.focus()}
                >
                  {tr('NAT ports ·')} {data.nat.length}
                </Button>
              )}
              <a className="host-link" href="#/settings/router">
                <Settings />
                {tr('Configure')}
              </a>
              <Button
                variant="secondary"
                disabled={busy}
                onClick={() => load(true)}
              >
                <RefreshCw className={busy ? 'spin' : ''} />
                {busy ? tr('Reading…') : tr('Refresh')}
              </Button>
            </div>
          </section>
          {status.error || stale ? (
            <Alert tone="warning">
              {status.error === 'auth'
                ? tr(
                    'Rejected Password. Suspended Synchronization. Upgrade Credentials in Configure.',
                  )
                : tr(
                    'Not updated router reading. Pilot will automatically try again.',
                  )}
            </Alert>
          ) : null}
          <small>
            {snapshot
              ? tr('Last reading ·') +
                ' ' +
                new Date(snapshot.checked_at).toLocaleString(locale)
              : tr('Waiting for the first reading')}
            {status.error !== 'auth' &&
              ' ' + tr('· Automatic update every 3 minutes')}
          </small>
          {data && (
            <>
              {isFritz(router) ? (
                <section className="panel router-toolbar">
                  <Network />
                  <strong>{tr('Local network')}</strong>
                  <span>{network?.lan}</span>
                  <span>
                    Ethernet ·{' '}
                    {network?.devices.filter((d) => d.link === 'wired').length}
                  </span>
                  <span>
                    Wi-Fi ·{' '}
                    {network?.devices.filter((d) => d.link === 'wifi').length}
                  </span>
                  {network?.mask && (
                    <span>
                      {tr('Mask ·')} {network.mask}
                    </span>
                  )}
                  {network?.dhcp != null && (
                    <span>
                      DHCP ·{' '}
                      {['1', 'true'].includes(network.dhcp)
                        ? [network.first, network.last]
                            .filter(Boolean)
                            .join(' – ') || tr('Active')
                        : tr('Disabled')}
                    </span>
                  )}
                  {data.wan && (
                    <span>
                      WAN ·{' '}
                      {[
                        data.wan.status === 'Connected'
                          ? tr('Connected [feminine]')
                          : data.wan.status,
                        data.wan.ip,
                        data.wan.uptime &&
                          Math.floor(data.wan.uptime / 60) + ' min',
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </span>
                  )}
                  {data.wifi?.map((w, i) => (
                    <span key={i}>
                      {w.ssid || 'Wi-Fi'} ·{' '}
                      {w.enabled
                        ? tr('Channel') + ' ' + (w.channel || 'auto')
                        : tr('Disabled [feminine]')}
                    </span>
                  ))}
                  <a
                    className="host-link"
                    href={
                      new URL(router.url).protocol +
                      '//' +
                      new URL(router.url).hostname +
                      '/'
                    }
                    target="_blank"
                    rel="noreferrer"
                  >
                    {tr('Manage DHCP on FRITZ!Box  ⁇')}
                  </a>
                </section>
              ) : (
                <div className="router-metrics">
                  <Metric
                    icon={RadioTower}
                    title={tr('Mobile network')}
                    value={mobile?.technology}
                    rows={[
                      [tr('Operator'), mobile?.operator],
                      [tr('RSRP power'), unit(mobile?.rsrp, 'dBm')],
                      [tr('RSRQ Quality'), unit(mobile?.rsrq, 'dB')],
                    ]}
                  />
                  <Metric
                    icon={ArrowDownUp}
                    title={tr('Mobile traffic')}
                    value={bytes(mobile?.total)}
                    rows={[
                      ['Download', rate(mobile?.download)],
                      ['Upload', rate(mobile?.upload)],
                      ['IPv4 WAN', ip(ipv4?.wan) || ip(network?.wan)],
                    ]}
                  />
                  <Metric
                    icon={Network}
                    title={tr('Local network')}
                    value={ip(ipv4?.lan) || ip(network?.lan)}
                    rows={[
                      [tr('Mask'), ip(ipv4?.mask)],
                      ['DHCP', enabled(ipv4?.dhcp)],
                      ['Gateway WAN', ip(ipv4?.gateway)],
                    ]}
                  />
                  <Metric
                    icon={Wifi}
                    title={tr('Active devices')}
                    value={network ? String(network.devices.length) : null}
                    rows={[
                      [
                        'Ethernet',
                        network
                          ? String(
                              network.devices.filter((d) => d.link === 'wired')
                                .length,
                            )
                          : null,
                      ],
                      ...[
                        ['2,4 GHz', 'wifi24', 'host_2g'],
                        ['5 GHz', 'wifi5', 'host_5g'],
                      ].map(([label, key, link]) => [
                        'Wi-Fi ' + label,
                        network?.[key]
                          ? tr('Active ·') +
                            ' ' +
                            network.devices.filter((d) => d.link === link)
                              .length
                          : enabled(network?.[key]),
                      ]),
                    ]}
                  />
                </div>
              )}
              <Clients
                key={router.model}
                readOnly={isFritz(router)}
                data={data}
                nodes={nodes}
                open={open}
                disabled={!!(stale || status.error || busy || error)}
              />
              <NatRules
                fritz={isFritz(router)}
                mappingIP={data.mappingIP}
                rules={data.nat}
                open={open}
                disabled={!!(stale || status.error || busy || error)}
              />
            </>
          )}
        </>
      )}
    </div>
  )
}
