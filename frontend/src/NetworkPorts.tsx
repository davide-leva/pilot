import type { DockerHost } from './inventory'
import { tr, locale } from './i18n.ts'
import React, { useEffect, useMemo, useState } from 'react'
import { Alert } from '@avel/ui'
import { Picker } from './Picker'
import { containers } from './api'
import { occupiedPorts, portRows } from './ports'
import './network-ports.css'
function Owners({ info }) {
  if (!info.bindings.length)
    return (
      <>
        {tr('Listening to the host')}{' '}
        <small>{[...info.addresses].join(', ')}</small>
      </>
    )
  return info.bindings.map(({ env, id, name, compose, port }) => (
    <div key={env + '-' + id + '-' + port.label}>
      <a className="host-link" href={'#/docker/container/' + env + '/' + id}>
        {name}
      </a>
      {port.links.map((s) => (
        <a className="host-link" key={s.id} href={'#/services/' + s.id}>
          {s.name}
        </a>
      ))}
      <small>
        {compose && compose + ' · '}
        {port.label} → {port.private_port}
      </small>
    </div>
  ))
}
export function NetworkPorts({ nodes, data, portHost, initialHost }) {
  const hosts = nodes.map((n) => n.data)
  const host =
    hosts.find((h) => h.id === String(portHost || initialHost)) ||
    (!portHost && (hosts.find((h) => h.online) || hosts[0]))
  const [inventory, setInventory] = useState<{
    host: { id: string; fresh: boolean }
    items: { env: DockerHost; rows: object[] | null }[]
    sample?: import('./metrics').Snapshot
  }>()
  const [protocol, setProtocol] = useState('tcp')
  const [filter, setFilter] = useState('all')
  const [search, setSearch] = useState('')
  const sample = data.interfaces?.find((s) => String(s.node_id) === host?.id)
  useEffect(() => {
    if (!host) return
    let active = true
    Promise.all(
      host.envs.map(async (env) => {
        try {
          return {
            env,
            rows: await containers(env),
          }
        } catch {
          return {
            env,
            rows: null,
          }
        }
      }),
    ).then((items) => {
      if (active)
        setInventory({
          host,
          items,
          sample,
        })
    })
    return () => {
      active = false
    }
  }, [host, sample])
  const network = inventory?.sample?.metrics?.network
  const items = inventory?.host.id === host?.id ? inventory?.items : undefined
  const complete =
    host?.online &&
    host.fresh &&
    inventory?.host.fresh &&
    host.envs.length &&
    host.envs.every((env) => env.stats?.reachable) &&
    network?.listeners_available &&
    items?.length &&
    items.every(({ env, rows }) => env.stats?.reachable && Array.isArray(rows))
  const ports = useMemo(
    () => occupiedPorts(protocol, network, items || [], data.services),
    [protocol, network, items, data.services],
  )
  const activeFilter = filter === 'free' && !complete ? 'all' : filter
  const rows = portRows(ports, complete, activeFilter, search)
  if (!host)
    return (
      <p>
        {tr('Host not available.')}{' '}
        <a className="host-link" href="#/network/ports">
          {tr('All hosts')}
        </a>
      </p>
    )
  return (
    <section className="panel network-ports">
      <div className="port-controls">
        <Picker
          aria-label="Host"
          value={host.id}
          options={hosts.map((h) => [h.id, h.name])}
          onValueChange={(id) => {
            location.hash = '/network/ports/' + id
          }}
        />
        <Picker
          aria-label={tr('Protocol')}
          value={protocol}
          options={[
            ['tcp', 'TCP'],
            ['udp', 'UDP'],
          ]}
          onValueChange={setProtocol}
        />
        <input
          type="search"
          aria-label={tr('Search for ports')}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder={tr('Port, range, container or service')}
        />
      </div>
      {!items ? (
        <p>{tr('Loading ports…')}</p>
      ) : (
        <>
          {!complete && (
            <Alert tone="warning" title={tr('Availability to check')}>
              {tr(
                'Incomplete or not recent data of agent or Docker. Only the ports found in the last available inventory are shown.',
              )}
            </Alert>
          )}
          <div className="port-filters">
            {[
              ['all', tr('All [feminine plural]')],
              [
                'used',
                ports.size === 1
                  ? tr('1 in use')
                  : ports.size + (' ' + tr('in use')),
              ],
              [
                'free',
                complete
                  ? ports.size === 65534
                    ? tr('1 free')
                    : (65535 - ports.size).toLocaleString(locale) +
                      (' ' + tr('free [feminine]'))
                  : tr('Free [plural]'),
              ],
            ].map(([key, label]) => (
              <button
                key={key}
                className={key}
                disabled={key === 'free' && !complete}
                aria-pressed={activeFilter === key}
                onClick={() => setFilter(key)}
              >
                {label}
              </button>
            ))}
            {inventory.sample?.collected_at && (
              <small>
                {tr('Detection of')}{' '}
                {new Date(inventory.sample.collected_at).toLocaleTimeString(
                  locale,
                )}
              </small>
            )}
          </div>
          <table>
            <thead>
              <tr>
                <th>
                  {tr('Port')} {protocol.toUpperCase()}
                </th>
                <th>{tr('Status')}</th>
                <th>{tr('Container / service')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(({ first, last, info }) => (
                <tr key={first} className={info ? 'used' : 'free'}>
                  <th scope="row">
                    {first}
                    {last > first && '–' + last}
                  </th>
                  <td>
                    <span>
                      {info
                        ? tr('In use')
                        : first === last
                          ? tr('Free')
                          : (last - first + 1).toLocaleString(locale) +
                            (' ' + tr('free [feminine]'))}
                    </span>
                  </td>
                  <td>{info && <Owners info={info} />}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {!rows.length && <p>{tr('No port matches the filters.')}</p>}
        </>
      )}
    </section>
  )
}
