import React, { useEffect, useState, useMemo } from 'react'
import { Badge, Button, Alert, EmptyState } from '@avel/ui'
import {
  ArrowLeft,
  SquareTerminal,
  RefreshCw,
  Cpu,
  MemoryStick,
  HardDrive,
  ArrowDownUp,
  Server,
  Clock,
  Container,
  Monitor,
  Boxes,
} from 'lucide-react'
import { hostHistory, demo } from './api'
import { topology } from './network'
import { samples, uptime } from './metrics'
import { bytes, percent } from './dockerData'
import { Picker } from './Picker'
import { MetricChart } from './MetricChart'
import './host.css'

const HostConsole = React.lazy(async () => {
  const component = await import('./HostConsole')
  await component.loadConsoleFont()
  return component
})

function capacity(item) {
  return item && Number.isFinite(item.total)
    ? bytes(item.used) + ' / ' + bytes(item.total)
    : ''
}
export function Fact({ icon: Icon, label, children }) {
  return (
    <div>
      <span>
        <Icon />
        {label}
      </span>
      <strong>{children ?? '—'}</strong>
    </div>
  )
}

export function HostPage({
  source,
  consoleView,
  id,
  data,
  errors,
  back,
  refresh,
  version,
  loading,
}) {
  const host = useMemo(
    () =>
      topology(data.network || [], data.docker, data.services).nodes.find(
        (n) =>
          source === 'docker'
            ? n.data.envs.some((env) => String(env.id) === id)
            : n.id === id,
      )?.data,
    [source, id, data],
  )
  const [result, setResult] = useState(null)
  const [iface, selectInterface] = useState('')
  const [minutes, range] = useState(60)
  const [hover, setHover] = useState(null)
  const nodeId = host?.id
  useEffect(() => {
    if (!nodeId) return
    let active = true
    setHover(null)
    hostHistory(nodeId)
      .then((history) => {
        if (active) setResult({ version, id: nodeId, points: history })
      })
      .catch((error) => {
        if (active)
          setResult({ version, id: nodeId, error: error.message, points: [] })
      })
    return () => {
      active = false
    }
  }, [nodeId, version])
  const ready = result && result.id === nodeId
  const refreshing = loading || !ready || result.version !== version
  const history = useMemo(
    () => (ready ? samples(result.points, nodeId, iface) : []),
    [result, nodeId, ready, iface],
  )
  const latest = history.at(-1)
  const end = latest?.time
  const start = end - (consoleView ? 15 : minutes) * 60000
  const points = history.filter((p) => p.time >= start)
  const metrics = latest?.metrics
  const identity = metrics?.identity
  const stale =
    (!demo && (!host?.online || !host?.fresh)) ||
    (latest &&
      Date.now() - end >
        Math.max(120000, 3000 * (latest.interval_seconds || 0)))
  const total =
    host?.envs.length &&
    host.envs.every(
      (e) => e.stats?.reachable && Number.isFinite(e.stats.num_containers),
    )
      ? host.envs.reduce((sum, e) => sum + e.stats.num_containers, 0)
      : null
  const charts = { points, start, end, hover, setHover }
  const path = '#/' + source + '/host/' + id
  useEffect(() => setHover(null), [consoleView])
  return (
    <div className="host-page">
      <button
        className="line back"
        onClick={
          consoleView
            ? () => {
                location.hash = path
              }
            : back
        }
      >
        <ArrowLeft />
        {consoleView
          ? 'Dettagli host'
          : source === 'docker'
            ? 'Docker'
            : 'Rete'}
      </button>
      {Object.entries(errors).map(([key, message]) => (
        <Alert key={key} tone="warning">
          {message}
        </Alert>
      ))}
      {!host ? (
        loading ||
        (!data.network && !data.docker && !Object.keys(errors).length) ? (
          <p>Caricamento host…</p>
        ) : (
          <EmptyState
            title="Host non disponibile"
            actions={<Button onClick={refresh}>Riprova</Button>}
          />
        )
      ) : (
        <>
          <div className="heading">
            <div>
              <div className="line">
                <h1>{host.name}</h1>
                {latest && (
                  <Badge tone={stale ? 'warning' : 'success'}>
                    {stale
                      ? host.online === false
                        ? 'Agent offline'
                        : 'Dati non recenti'
                      : demo
                        ? 'Dati demo'
                        : 'Agent attivo'}
                  </Badge>
                )}
              </div>
              <p>
                {[host.address, latest?.hostname, identity?.arch]
                  .filter(Boolean)
                  .join(' · ')}
              </p>
              {!demo && /^\d+$/.test(nodeId) && (
                <a className="host-link" href={'#/logs/' + nodeId + '/host'}>
                  Log dell’host
                </a>
              )}
            </div>
            <div className="actions">
              {!consoleView && /^\d+$/.test(nodeId) && (
                <Button
                  onClick={() => {
                    location.hash = path + '/console'
                  }}
                >
                  <SquareTerminal /> Console
                </Button>
              )}
              <Button
                variant="secondary"
                disabled={refreshing}
                onClick={refresh}
              >
                <RefreshCw className={refreshing ? 'spin' : ''} />
                Aggiorna
              </Button>
            </div>
          </div>
          {consoleView ? (
            <React.Suspense fallback={<p>Caricamento console…</p>}>
              <HostConsole
                key={nodeId}
                host={host}
                charts={charts}
                error={ready && result.error}
              />
            </React.Suspense>
          ) : (
            <>
              <div className="panel facts">
                <Fact icon={Monitor} label="Sistema operativo">
                  {[
                    identity?.platform || identity?.os,
                    identity?.platform_version,
                  ]
                    .filter(Boolean)
                    .join(' ')}
                </Fact>
                <Fact icon={Server} label="Kernel">
                  {identity?.kernel_version}
                </Fact>
                <Fact icon={Cpu} label="CPU logiche">
                  {metrics?.cpu?.logical_count}
                </Fact>
                <Fact icon={Clock} label="Uptime">
                  {uptime(identity?.uptime_seconds)}
                </Fact>
                <Fact icon={Container} label="Container">
                  {total ?? '—'}
                </Fact>
                <Fact icon={Boxes} label="Servizi">
                  {errors.services ? '—' : String(host.services.length)}
                </Fact>
              </div>
              {!ready ? (
                <p>Caricamento metriche…</p>
              ) : result.error ? (
                <Alert tone="danger" title="Storico non disponibile">
                  {result.error}
                </Alert>
              ) : !latest ? (
                <div className="panel">
                  <EmptyState
                    title="In attesa dei dati dell’agent"
                    description={
                      nodeId.startsWith('docker-')
                        ? 'Collega l’ambiente Docker a un nodo di rete per ricevere le metriche.'
                        : 'I grafici appariranno quando Pilot riceverà le prime misure per questo host.'
                    }
                  />
                </div>
              ) : (
                <>
                  <div className="history-heading">
                    <div>
                      <h2>Prestazioni</h2>
                      <p>
                        Ultimo campione · {new Date(end).toLocaleString('it')}
                      </p>
                    </div>
                    <Picker
                      aria-label="Interfaccia per il traffico"
                      value={iface}
                      onValueChange={selectInterface}
                      options={[
                        ['', 'Traffico · Interfacce fisiche'],
                        ...(metrics?.network?.io || []).map((p) => [
                          p.name,
                          'Traffico · ' + p.name,
                        ]),
                      ]}
                    />
                    <div className="periods">
                      {[15, 60, 120].map((m) => (
                        <button
                          key={m}
                          aria-pressed={minutes === m}
                          onClick={() => {
                            range(m)
                            setHover(null)
                          }}
                        >
                          {m === 15 ? '15 min' : m / 60 + ' h'}
                        </button>
                      ))}
                    </div>
                  </div>
                  <div className="charts">
                    <MetricChart
                      {...charts}
                      icon={Cpu}
                      metric="cpu"
                      title="CPU"
                      caption="Utilizzo"
                    />
                    <MetricChart
                      {...charts}
                      icon={MemoryStick}
                      metric="ram"
                      title="Memoria"
                      caption={capacity(metrics.memory)}
                    />
                    <MetricChart
                      {...charts}
                      icon={HardDrive}
                      metric="disk"
                      title={'Disco ' + (latest.volume?.mountpoint || '')}
                      caption={capacity(latest.volume)}
                    />
                    <MetricChart
                      {...charts}
                      icon={ArrowDownUp}
                      metric="down"
                      title={iface ? 'Traffico · ' + iface : 'Traffico di rete'}
                      caption="Ricezione / Invio"
                    />
                  </div>
                </>
              )}
              <div className="charts more-info">
                <section className="panel">
                  <h2>File system</h2>
                  {metrics?.disk?.filesystems?.length ? (
                    metrics.disk.filesystems.map((f, i) => (
                      <div className="host-row" key={i}>
                        <strong>{f.mountpoint}</strong>
                        <span>{f.fstype}</span>
                        <span>
                          {capacity(f)} · {percent(f.used_percent)}
                        </span>
                      </div>
                    ))
                  ) : (
                    <p>Nessun dato disponibile</p>
                  )}
                </section>
                <section className="panel">
                  <h2>Servizi associati</h2>
                  {host.services.length ? (
                    host.services.map((s) => (
                      <div key={s.id} className="host-row">
                        <a className="host-link" href={'#/services/' + s.id}>
                          {s.name}
                        </a>
                        <span>{s.domain}</span>
                      </div>
                    ))
                  ) : (
                    <p>
                      {errors.services
                        ? 'Servizi non disponibili'
                        : 'Nessun servizio associato'}
                    </p>
                  )}
                </section>
              </div>
            </>
          )}
        </>
      )}
    </div>
  )
}
