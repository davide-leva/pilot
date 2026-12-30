import { tr, locale } from './i18n.ts'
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
import { inspectContainer } from './api'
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
  return new Date(value).toLocaleString(locale)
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
function Fields({ items }: { items: Record<string, React.ReactNode> }) {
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
  const [inspection, setInspection] = useState<{
    container?: object
    data?: Awaited<ReturnType<typeof inspectContainer>>
    error?: string
  }>({})
  const current = result.host === host
  const container = current && result.rows?.find((c) => c.id === id)
  useEffect(() => {
    if (!container) return
    let active = true
    inspectContainer(host, container).then(
      (data) => {
        if (active)
          setInspection({
            container,
            data,
          })
      },
      (error) => {
        if (active)
          setInspection({
            container,
            error: error.message,
          })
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
      {
        ...container,
        state: info?.state || container.state,
      },
      services,
    )
  const busy = loading || !current || (container && !ready)
  const stopped = row?.rawState === 'exited' || row?.rawState === 'dead'
  const health = {
    healthy: tr('Passed'),
    unhealthy: tr('Not passed'),
    starting: tr('Starting'),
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
            {container && (
              <a
                className="host-link"
                href={'#/logs/' + host.hostNodeId + '/' + container.id}
              >
                {tr('Container log')}
              </a>
            )}
            {container &&
              sharedNetworks({
                containers: result.rows,
              }).some(
                (g) => g.owner === container || g.members.includes(container),
              ) && (
                <a href="#/docker/shared" className="host-link">
                  {tr('Shared network · View dependencies')}
                </a>
              )}
          </div>
        </div>
        <Button variant="secondary" disabled={!!busy} onClick={refresh}>
          <RefreshCw className={busy ? 'spin' : ''} />
          {tr('Refresh')}
        </Button>
      </div>
      {container && (
        <DockerControls host={host} rows={[container]} loading={loading} />
      )}
      {!current ? (
        <p>{tr('Loading container…')}</p>
      ) : result.error ? (
        <Alert tone="danger">{result.error}</Alert>
      ) : !container ? (
        <EmptyState
          title={tr('Container not found')}
          description={tr('The container is no longer present on this host.')}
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
            <Fact icon={MemoryStick} label={tr('Memory')}>
              {bytes(row.ram)}
            </Fact>
            <Fact icon={RotateCw} label={tr('Restarts')}>
              {info?.restarts}
            </Fact>
            <Fact
              icon={Clock}
              label={stopped ? tr('Stopped on') : tr('Started on')}
            >
              {date(stopped ? info?.finished : info?.started)}
            </Fact>
          </div>
          {error && (
            <Alert
              title={tr('Docker Configuration not available')}
              tone="warning"
            >
              {error}
            </Alert>
          )}
          <div className="container-sections">
            <Panel title={tr('Configuration')} icon={Settings2}>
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
                  ...(stopped
                    ? {
                        'Codice di uscita': info?.exitCode,
                      }
                    : {}),
                }}
              />
            </Panel>
            <Panel title={tr('Ports and services')} icon={Cable}>
              {!services && <p>{tr('Services not available')}</p>}
              {published.length > 0 && (
                <div className="port-row port-header">
                  <span>{tr('Host')}</span>
                  <span>{tr('Container')}</span>
                  <span>{tr('Service')}</span>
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
              {!published.length && <p>{tr('No published ports')}</p>}
              {internal.length > 0 && (
                <p>
                  {tr('Internal ports ·')}{' '}
                  {internal
                    .map((p) => p.private_port + '/' + p.type)
                    .join(', ')}
                </p>
              )}
            </Panel>
            <Panel title={tr('Docker networks')} icon={Network}>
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
                      ? tr('Loading…')
                      : error
                        ? tr('Networks not available')
                        : tr('No connected network'))}
                </p>
              )}
            </Panel>
            <Panel title={tr('Volumes and mounts')} icon={HardDrive}>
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
                      {m.writable ? tr('Reading and writing') : tr('Read-only')}
                    </Badge>
                  </div>
                ))
              ) : (
                <p>
                  {!ready
                    ? tr('Loading…')
                    : error
                      ? tr('Volumes not available')
                      : tr('No volume mounted')}
                </p>
              )}
            </Panel>
          </div>
        </>
      )}
    </div>
  )
}
