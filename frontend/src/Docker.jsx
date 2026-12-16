import React, { useEffect, useState } from 'react'
import { Alert, Badge, EmptyState } from '@avel/ui'
import { Server, Link2, Plus } from 'lucide-react'
import { containers, demo } from './api'
import { address, bytes, containerRow, endpoint, percent } from './dockerData'
import { Stacks } from './Stacks'
import { ContainerPage } from './ContainerPage'
import { Artwork } from './Artwork'
import { ResourceDialog } from './Dialogs'

export function dockerCell(key, row, onPort) {
  if (key === 'cpu') return percent(row.cpu)
  if (key === 'ram') return bytes(row.ram)
  if (key === 'state')
    return (
      <Badge
        tone={
          {
            running: 'success',
            dead: 'danger',
            paused: 'warning',
            restarting: 'warning',
          }[row.rawState]
        }
      >
        {row.state}
      </Badge>
    )
  if (key !== 'published' || !row.ports.length) return row[key]
  return (
    <div className="ports">
      {row.ports.map((port) => {
        if (!demo || port.type !== 'tcp' || !port.links)
          return <span key={port.label}>{port.label}</span>
        return (port.links.length ? port.links : [null]).map((service) => {
          const title = service
            ? 'Apri ' + service.name + ' · ' + service.domain
            : 'Crea servizio'
          return (
            <button
              key={port.label + '-' + service?.id}
              className={service ? 'linked' : ''}
              title={title}
              aria-label={title + ' · Porta ' + port.label}
              onClick={(e) => {
                e.stopPropagation()
                onPort(row, port, service)
              }}
            >
              {service ? <Link2 /> : <Plus />}
              {port.label}
              {port.links.length > 1 ? ' · ' + service.name : ''}
            </button>
          )
        })
      })}
    </div>
  )
}

export function Docker({
  initialHost,
  stacks,
  detail,
  loading,
  hosts,
  services,
  Inventory,
  open,
  refresh,
}) {
  const [selected, select] = useState(Number(initialHost))
  const [result, setResult] = useState({})
  const [draft, setDraft] = useState()
  const target = detail || stacks
  const host = target
    ? hosts.find((h) => String(h.id) === target.host)
    : hosts.find((h) => h.id === selected) || hosts[0]
  useEffect(() => {
    if (target) select(Number(target.host))
  }, [target])
  useEffect(() => {
    if (!host) return
    let active = true
    containers(host).then(
      (rows) => {
        if (active) setResult({ host, rows })
      },
      (error) => {
        if (active) setResult({ host, error: error.message })
      },
    )
    return () => {
      active = false
    }
  }, [host])
  if (!host)
    return (
      <EmptyState
        actions={target ? <a href="#/docker">Torna a Docker</a> : undefined}
        title={target ? 'Host non disponibile' : 'Nessun host Docker'}
        description="Non ci sono host configurati."
      />
    )
  function onPort(row, port, service) {
    if (service) return open(service)
    setDraft({
      host: host.name,
      hostId: host.id,
      containerId: port.app || row.id,
      name: port.app || row.name,
      port: port.public_port,
      upstream: endpoint(host, port),
    })
  }
  return (
    <>
      {!demo && (
        <p className="server-note">
          {host.collected_at
            ? 'Ultimo inventario · ' +
              new Date(host.collected_at).toLocaleString('it-IT')
            : 'Nessun inventario disponibile'}
        </p>
      )}
      {!demo && !host.stats?.reachable && (
        <Alert tone="warning">
          {!host.online
            ? 'Agent offline.'
            : 'Docker non disponibile o dati non recenti.'}
          {host.collected_at && ' Sono visualizzati gli ultimi dati salvati.'}
        </Alert>
      )}
      {detail && (
        <ContainerPage
          key={detail.host + '-' + detail.id}
          host={host}
          id={detail.id}
          result={result}
          services={services}
          refresh={refresh}
          loading={loading}
        />
      )}
      <div hidden={!!detail}>
        <div className="cards hosts">
          {hosts.map((h) => {
            const offline = h.stats?.reachable === false
            const stats = offline ? null : h.stats
            return (
              <button
                key={h.id}
                className="panel"
                aria-pressed={host === h}
                onClick={() =>
                  stacks
                    ? (location.hash = '/docker/stacks/' + h.id)
                    : select(h.id)
                }
              >
                <Artwork
                  kind="docker"
                  id={'host-' + h.id}
                  containerCount={stats?.num_containers}
                />
                <span>
                  <Server />
                  {h.name}
                </span>
                <small>{address(h)}</small>
                <strong>
                  {stats?.num_containers ?? '—'} <small>container</small>
                </strong>
                <small>
                  {offline
                    ? 'Non raggiungibile'
                    : 'CPU ' +
                      percent(stats?.cpu_usage) +
                      ' · RAM ' +
                      bytes(stats?.ram_usage) +
                      (stats?.ram_total ? ' / ' + bytes(stats.ram_total) : '')}
                </small>
              </button>
            )
          })}
        </div>
        <div className="line docker-mode">
          <div className="periods">
            <button
              aria-pressed={!stacks}
              onClick={() => (location.hash = '/docker')}
            >
              Container
            </button>
            <button
              aria-pressed={!!stacks}
              onClick={() => (location.hash = '/docker/stacks/' + host.id)}
            >
              Stack
            </button>
          </div>
          <a className="host-link" href={'#/docker/host/' + host.id}>
            Dettaglio host
          </a>
        </div>
        {demo && !services && (
          <Alert tone="warning">
            Servizi non disponibili. Collegamenti delle porte sospesi.
          </Alert>
        )}
        {result.host !== host &&
        !((stacks || !demo) && result.host?.id === host.id) ? (
          <p>Caricamento container…</p>
        ) : result.error ? (
          <Alert tone="danger" title={host.name}>
            {result.error}
          </Alert>
        ) : stacks ? (
          <Stacks
            key={host.id + ':' + stacks.name}
            selected={stacks.name}
            host={host}
            rows={result.rows}
            services={services}
            refresh={refresh}
            loading={loading || result.host !== host}
          />
        ) : (
          <Inventory
            key={host.id}
            kind="docker"
            title={'Container · ' + host.name}
            rows={result.rows.map((c) => containerRow(host, c, services))}
            open={(row) => {
              location.hash = '/docker/container/' + host.id + '/' + row.id
            }}
            onPort={onPort}
          />
        )}
      </div>
      {draft && (
        <ResourceDialog
          kind="services"
          draft={draft}
          close={() => setDraft(undefined)}
          refresh={refresh}
        />
      )}
    </>
  )
}
