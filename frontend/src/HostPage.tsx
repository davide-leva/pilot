import { tr, locale } from './i18n.ts'
import { InventoryCheck } from './OperationDecision'
import * as consoleModule from './HostConsole'
import { HostFiles } from './HostFiles'
import { AgentVersion } from './AgentVersion'
import React, { useEffect, useState, useMemo } from 'react'
import { Badge, Button, Alert, EmptyState, SegmentedControl } from '@avel/ui'
import {
  ArrowLeft,
  SquareTerminal,
  FolderOpen,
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
import { hostHistory } from './api'
import { topology } from './network'
import { samples, uptime } from './metrics'
import { bytes, percent } from './dockerData'
import { Picker } from './Picker'
import { MetricChart } from './MetricChart'
import './host.css'
const HostConsole = React.lazy(async () => {
  // Keep the terminal in this build even when the server updates between clicks.
  await consoleModule.loadConsoleFont()
  return consoleModule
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
  filesView,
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
        if (active)
          setResult({
            version,
            id: nodeId,
            points: history,
          })
      })
      .catch((error) => {
        if (active)
          setResult({
            version,
            id: nodeId,
            error: error.message,
            points: [],
          })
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
    !host?.online ||
    !host?.fresh ||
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
  const charts = {
    points,
    start,
    end,
    hover,
    setHover,
  }
  const path = '#/' + source + '/host/' + id
  useEffect(() => setHover(null), [consoleView])
  return (
    <div className="host-page">
      <button
        className="line back"
        onClick={
          consoleView || filesView
            ? () => {
                location.hash = path
              }
            : back
        }
      >
        <ArrowLeft />
        {consoleView || filesView
          ? tr('Host Details')
          : source === 'docker'
            ? 'Docker'
            : tr('Network')}
      </button>
      {Object.entries<string>(errors).map(([key, message]) => (
        <Alert key={key} tone="warning">
          {message}
        </Alert>
      ))}
      {!host ? (
        loading ||
        (!data.network && !data.docker && !Object.keys(errors).length) ? (
          <p>{tr('Loading the host…')}</p>
        ) : (
          <EmptyState
            title={tr('Host not available')}
            actions={<Button onClick={refresh}>{tr('Retry')}</Button>}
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
                        : tr('Recent data')
                      : tr('Active agent')}
                  </Badge>
                )}
              </div>
              <p>
                {[host.address, latest?.hostname, identity?.arch]
                  .filter(Boolean)
                  .join(' · ')}
              </p>
              {!consoleView && host.agent_id && (
                <AgentVersion key={host.agent_id} host={host} />
              )}
              {!consoleView && /^\d+$/.test(nodeId) && (
                <a className="host-link" href={'#/logs/' + nodeId + '/host'}>
                  {tr('Host Log')}
                </a>
              )}
            </div>
            <div className="actions">
              {!consoleView && host.agent_id && /^\d+$/.test(nodeId) && (
                <InventoryCheck key={nodeId} host={host} />
              )}
              <Button
                onClick={() => {
                  location.hash = '/network/ports/' + nodeId
                }}
              >
                {tr('Ports')}
              </Button>
              {!consoleView && /^\d+$/.test(nodeId) && (
                <Button
                  onClick={() => {
                    location.hash = path + '/console'
                  }}
                >
                  <SquareTerminal /> Console
                </Button>
              )}
              {/^\d+$/.test(nodeId) && (
                <Button
                  variant={filesView ? 'secondary' : 'primary'}
                  aria-pressed={filesView}
                  onClick={() => {
                    location.hash = path + '/files'
                  }}
                >
                  <FolderOpen /> Files
                </Button>
              )}
              {!filesView && (
                <Button
                  variant="secondary"
                  disabled={refreshing}
                  onClick={refresh}
                >
                  <RefreshCw className={refreshing ? 'spin' : ''} />
                  {tr('Refresh')}
                </Button>
              )}
            </div>
          </div>
          {filesView ? (
            <HostFiles key={nodeId} host={host} nodes={data.network || []} />
          ) : consoleView ? (
            <React.Suspense fallback={<p>{tr('Loading console…')}</p>}>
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
                <Fact icon={Monitor} label={tr('Operating system')}>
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
                <Fact icon={Cpu} label={tr('logical CPUs')}>
                  {metrics?.cpu?.logical_count}
                </Fact>
                <Fact icon={Clock} label="Uptime">
                  {uptime(identity?.uptime_seconds)}
                </Fact>
                <Fact icon={Container} label="Container">
                  {total ?? '—'}
                </Fact>
                <Fact icon={Boxes} label={tr('Services')}>
                  {errors.services ? '—' : String(host.services.length)}
                </Fact>
              </div>
              {!ready ? (
                <p>{tr('Loading metrics…')}</p>
              ) : result.error ? (
                <Alert tone="danger" title={tr('Historic not available')}>
                  {result.error}
                </Alert>
              ) : !latest ? (
                <div className="panel">
                  <EmptyState
                    title={tr('Waiting for the data of the agent')}
                    description={
                      nodeId.startsWith('docker-')
                        ? tr(
                            'Connect the Docker environment to a network node to receive metrics.',
                          )
                        : tr(
                            'The charts will appear when Pilot receives the first measurements for this host.',
                          )
                    }
                  />
                </div>
              ) : (
                <>
                  <div className="history-heading">
                    <div>
                      <h2>{tr('Performance')}</h2>
                      <p>
                        {tr('Last sample ·')}{' '}
                        {new Date(end).toLocaleString(locale)}
                      </p>
                    </div>
                    <Picker
                      aria-label={tr('Traffic interface')}
                      value={iface}
                      onValueChange={selectInterface}
                      options={[
                        ['', tr('Traffic · Physical Interfaces')],
                        ...(metrics?.network?.io || []).map((p) => [
                          p.name,
                          tr('Traffic ·') + ' ' + p.name,
                        ]),
                      ]}
                    />
                    <SegmentedControl
                      label={tr('Performance range')}
                      value={String(minutes)}
                      options={[
                        {
                          value: '15',
                          label: '15 min',
                        },
                        {
                          value: '60',
                          label: '1 h',
                        },
                        {
                          value: '120',
                          label: '2 h',
                        },
                      ]}
                      onValueChange={(value) => {
                        range(Number(value))
                        setHover(null)
                      }}
                    />
                  </div>
                  <div className="charts">
                    <MetricChart
                      {...charts}
                      icon={Cpu}
                      metric="cpu"
                      title="CPU"
                      caption={tr('Usage')}
                    />
                    <MetricChart
                      {...charts}
                      icon={MemoryStick}
                      metric="ram"
                      title={tr('Memory')}
                      caption={capacity(metrics.memory)}
                    />
                    <MetricChart
                      {...charts}
                      icon={HardDrive}
                      metric="disk"
                      title={
                        tr('Disk') + ' ' + (latest.volume?.mountpoint || '')
                      }
                      caption={capacity(latest.volume)}
                    />
                    <MetricChart
                      {...charts}
                      icon={ArrowDownUp}
                      metric="down"
                      title={
                        iface
                          ? tr('Traffic ·') + ' ' + iface
                          : tr('Network traffic')
                      }
                      caption={tr('Receiving / Sending')}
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
                    <p>{tr('No data available')}</p>
                  )}
                </section>
                <section className="panel">
                  <h2>{tr('Associated Services')}</h2>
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
                        ? tr('Services not available')
                        : tr('No associated service')}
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
