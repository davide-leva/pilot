import React, { useEffect, useState } from 'react'
import { Alert, Badge, Button, EmptyState } from '@avel/ui'
import {
  ArrowLeft,
  RefreshCw,
  Container,
  Cpu,
  MemoryStick,
  Server,
  Layers,
  RotateCw,
  Clock,
  Network,
  HardDrive,
  Settings2,
  Cable,
  Link2,
  ArrowRight,
} from 'lucide-react'
import { inspectContainer, demo } from './api'
import { containerRow, bytes, percent } from './dockerData'
import { DockerControls } from './DockerControls'
import { sharedNetworks } from './management'
import { Fact } from './HostPage'
import './container.css'

function date(value) {
  if (
    !value ||
    value.startsWith('0001-') ||
    !Number.isFinite(Date.parse(value))
  )
    return '—'
  return new Date(value).toLocaleString('it')
}
function Panel({ title, icon: Icon, children }) {
  return (
    <section className="panel">
      <div className="line">
        <Icon />
        <h2>{title}</h2>
      </div>
      {children}
    </section>
  )
}
function Fields({ items }) {
  return (
    <dl>
      {Object.entries(items).map(([label, value]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value ?? '—'}</dd>
        </div>
      ))}
    </dl>
  )
}
export function ContainerPage({
  host,
  id,
  result,
  services,
  refresh,
  loading,
}) {
  const [inspection, setInspection] = useState({})
  const current = result.host === host
  const container = current && result.rows?.find((c) => c.id === id)
  useEffect(() => {
    if (!container) return
    let active = true
    inspectContainer(host, container).then(
      (data) => {
        if (active) setInspection({ container, data })
      },
      (error) => {
        if (active) setInspection({ container, error: error.message })
      },
    )
    return () => {
      active = false
    }
  }, [host, container])
  const ready = !!container && inspection.container === container
  const info = ready ? inspection.data : null
  const error = ready && inspection.error
  const row =
    container &&
    containerRow(
      host,
      { ...container, state: info?.state || container.state },
      services,
    )
  const busy = loading || !current || (container && !ready)
  const stopped = row?.rawState === 'exited' || row?.rawState === 'dead'
  const health = {
    healthy: 'Superato',
    unhealthy: 'Non superato',
    starting: 'In avvio',
  }
  const published = row?.ports || []
  const internal = (container?.ports || []).filter(
    (p) => !p.published && p.private_port,
  )
  return (
    <div className="container-page">
      <a href="#/docker" className="back">
        <ArrowLeft />
        Docker · {host.name}
      </a>
      <div className="heading">
        <div className="line container-title">
          <span className="device">
            <Container />
          </span>
          <div>
            <div className="line">
              <h1>{row?.name || 'Container'}</h1>
              {row && (
                <Badge
                  tone={
                    row.rawState === 'running'
                      ? 'success'
                      : row.rawState === 'dead'
                        ? 'danger'
                        : row.rawState === 'restarting'
                          ? 'warning'
                          : 'neutral'
                  }
                >
                  {row.state}
                </Badge>
              )}
            </div>
            <p>{info?.image || row?.image}</p>
            {!demo && container && (
              <a
                className="host-link"
                href={'#/logs/' + host.hostNodeId + '/' + container.id}
              >
                Log del container
              </a>
            )}
            {container &&
              sharedNetworks({ containers: result.rows }).some(
                (g) => g.owner === container || g.members.includes(container),
              ) && (
                <a href="#/network/shared" className="host-link">
                  Rete condivisa · Vedi dipendenze
                </a>
              )}
          </div>
        </div>
        <Button variant="secondary" disabled={!!busy} onClick={refresh}>
          <RefreshCw className={busy ? 'spin' : ''} />
          Aggiorna
        </Button>
      </div>
      {!demo && container && (
        <DockerControls host={host} rows={[container]} loading={loading} />
      )}
      {!current ? (
        <p>Caricamento container…</p>
      ) : result.error ? (
        <Alert tone="danger">{result.error}</Alert>
      ) : !container ? (
        <EmptyState
          title="Container non trovato"
          description="Il container non è più presente su questo host."
        />
      ) : (
        <>
          <div className="panel facts">
            <Fact icon={Server} label="Host">
              <a className="host-link" href={'#/docker/host/' + host.id}>
                {host.name}
              </a>
            </Fact>
            <Fact icon={Layers} label="Stack">
              {row.stack === '—' ? (
                '—'
              ) : (
                <a
                  className="host-link"
                  href={
                    '#/docker/stacks/' +
                    host.id +
                    '/' +
                    encodeURIComponent(row.stack)
                  }
                >
                  {row.stack}
                </a>
              )}
            </Fact>
            <Fact icon={Cpu} label="CPU">
              {percent(row.cpu)}
            </Fact>
            <Fact icon={MemoryStick} label="Memoria">
              {bytes(row.ram)}
            </Fact>
            <Fact icon={RotateCw} label="Riavvii">
              {info?.restarts}
            </Fact>
            <Fact icon={Clock} label={stopped ? 'Arrestato il' : 'Avviato il'}>
              {date(stopped ? info?.finished : info?.started)}
            </Fact>
          </div>
          {error && (
            <Alert title="Configurazione Docker non disponibile" tone="warning">
              {error}
            </Alert>
          )}
          <div className="container-sections">
            <Panel title="Configurazione" icon={Settings2}>
              <Fields
                items={{
                  'ID container': <code>{info?.id || id}</code>,
                  Immagine: info?.image || row.image,
                  Hostname: info?.hostname,
                  'Creato il': date(info?.created || container.created),
                  'Politica di riavvio': info?.policy || '—',
                  ...(info?.health
                    ? {
                        'Controllo di integrità':
                          health[info.health] || info.health,
                      }
                    : {}),
                  ...(stopped ? { 'Codice di uscita': info?.exitCode } : {}),
                }}
              />
            </Panel>
            <Panel title="Porte e servizi" icon={Cable}>
              {!services && <p>Servizi non disponibili</p>}
              {published.length > 0 && (
                <div className="port-row port-header">
                  <span>Host</span>
                  <span>Container</span>
                  <span>Servizio</span>
                </div>
              )}
              {published.map((p) => (
                <div className="port-row" key={p.label}>
                  <code>{p.label}</code>
                  <code>
                    <ArrowRight />
                    {p.private_port}/{p.type}
                  </code>
                  <div>
                    {demo && p.app && (
                      <a
                        className="host-link"
                        href={'#/docker/container/' + host.id + '/' + p.app}
                      >
                        {p.app}
                      </a>
                    )}
                    {p.links?.length
                      ? p.links.map((s) => (
                          <div className="service-entry" key={s.id}>
                            <a
                              className="host-link"
                              href={'#/services/' + s.id}
                            >
                              <Link2 />
                              {s.name}
                            </a>
                            <span>{s.domain}</span>
                          </div>
                        ))
                      : p.app
                        ? null
                        : '—'}
                  </div>
                </div>
              ))}
              {!published.length && <p>Nessuna porta pubblicata</p>}
              {internal.length > 0 && (
                <p>
                  Porte interne ·{' '}
                  {internal
                    .map((p) => p.private_port + '/' + p.type)
                    .join(', ')}
                </p>
              )}
            </Panel>
            <Panel title="Reti Docker" icon={Network}>
              {info?.networks.length ? (
                info.networks.map((net) => (
                  <div key={net.name}>
                    <h3>{net.name}</h3>
                    <Fields
                      items={{
                        'Indirizzo IP': net.ip || '—',
                        Gateway: net.gateway || '—',
                      }}
                    />
                  </div>
                ))
              ) : (
                <p>
                  {info?.mode ||
                    container.network_mode ||
                    (!ready
                      ? 'Caricamento…'
                      : error
                        ? 'Reti non disponibili'
                        : 'Nessuna rete collegata')}
                </p>
              )}
            </Panel>
            <Panel title="Volumi e mount" icon={HardDrive}>
              {info?.mounts.length ? (
                info.mounts.map((m, i) => (
                  <div className="mount" key={i}>
                    <div>
                      <strong>{m.source || m.type}</strong>
                      <code>
                        <ArrowRight />
                        {m.destination}
                      </code>
                    </div>
                    <Badge>
                      {m.writable ? 'Lettura e scrittura' : 'Sola lettura'}
                    </Badge>
                  </div>
                ))
              ) : (
                <p>
                  {!ready
                    ? 'Caricamento…'
                    : error
                      ? 'Volumi non disponibili'
                      : 'Nessun volume montato'}
                </p>
              )}
            </Panel>
          </div>
        </>
      )}
    </div>
  )
}
