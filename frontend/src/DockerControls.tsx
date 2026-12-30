import { tr } from './i18n.ts'
import { useOperationDialog } from './OperationDecision'
import React, { useEffect, useState } from 'react'
import { Alert, Button, Badge } from '@avel/ui'
import { Play, Square, RefreshCw } from 'lucide-react'
import { containers, prepareDocker } from './api'
import { sharedNetworks } from './management'
import { targets } from './operations'

const commands = [
  ['start', tr('Start'), Play],
  ['stop', tr('Stop'), Square],
  ['restart', tr('Restart'), RefreshCw],
] as const

export function DockerControls({
  host,
  rows,
  stack,
  loading,
}: {
  host: import('./inventory').DockerHost
  rows: { id: string }[]
  stack?: string
  loading: boolean
}) {
  const { prepare, pending, feedback } = useOperationDialog()
  return (
    <div className="docker-controls">
      <div className="actions">
        {commands.map(([key, label, Icon]) => (
          <Button
            key={key}
            variant="secondary"
            disabled={
              loading ||
              pending ||
              !host.stats?.reachable ||
              !targets({ containers: rows }, key).length
            }
            onClick={() =>
              prepare(
                () =>
                  prepareDocker(
                    host.hostNodeId,
                    key,
                    stack ? { stack } : { container: rows[0].id },
                  ),
                host.name,
                'docker.' + key,
              )
            }
          >
            <Icon />
            {label}
          </Button>
        ))}
      </div>
      {feedback}
    </div>
  )
}

function name(c) {
  return c.names?.[0]?.replace(/^\//, '') || c.id.slice(0, 12)
}
function endpoint(ip = '0.0.0.0', port) {
  return (ip.includes(':') ? '[' + ip + ']' : ip) + ':' + port
}
function ContainerLink({ host, c }) {
  return (
    <a
      className="host-link"
      href={'#/docker/container/' + host.id + '/' + c.id}
    >
      {c.labels?.['com.docker.compose.project'] &&
        c.labels['com.docker.compose.project'] + ' / '}
      {name(c)}
    </a>
  )
}

function HostNetworks({ host, network }) {
  const [result, set] = useState(null)
  useEffect(() => {
    let active = true
    containers(host).then(
      (rows) => {
        if (active) set({ rows })
      },
      (error) => {
        if (active) set({ error: error.message })
      },
    )
    return () => {
      active = false
    }
  }, [host])
  const groups = sharedNetworks({ containers: result?.rows || [] })
  const listeners = network?.listeners || []
  return (
    <section className="panel plan">
      <h2>{host.name}</h2>
      {!host.stats?.reachable && (
        <Alert tone="warning">{tr('Inventory not updated')}</Alert>
      )}
      {!result ? (
        <p>{tr('Loading…')}</p>
      ) : result.error ? (
        <Alert tone="danger">{result.error}</Alert>
      ) : !groups.length ? (
        <p>{tr('No shared namespace detected.')}</p>
      ) : (
        groups.map(({ owner, ref, members }) => (
          <article className="plan-event" key={members[0].id}>
            {owner ? (
              <div className="plan-row">
                <h3>
                  {tr('Owner ·')} <ContainerLink host={host} c={owner} />
                </h3>
                <Badge tone={owner.state === 'running' ? 'success' : 'warning'}>
                  {owner.state}
                </Badge>
              </div>
            ) : (
              <Alert tone="warning">
                {tr('Unidentified owner ·')} {ref}
              </Alert>
            )}
            {members.map((c) => (
              <p key={c.id}>
                {tr('User ·')} <ContainerLink host={host} c={c} /> · {c.state}
              </p>
            ))}
            {owner && (
              <>
                <h4>{tr('Publications of the owner')}</h4>
                {owner.ports?.some((p) => p.published) ? (
                  owner.ports
                    .filter((p) => p.published)
                    .map((p, i) => (
                      <p key={i}>
                        {endpoint(p.ip, p.public_port)} → {p.private_port}/
                        {p.type} {tr('· Application to check')}
                      </p>
                    ))
                ) : (
                  <p>{tr('No published ports.')}</p>
                )}
              </>
            )}
          </article>
        ))
      )}
      <details>
        <summary>
          {tr('Socket listening to the host ·')}{' '}
          {network?.listeners_available
            ? listeners.length
            : tr('not available [plural]')}
        </summary>
        {network?.listeners_available &&
          listeners.map((s, i) => (
            <p key={i}>
              {endpoint(s.ip, s.port)}/{s.protocol}
            </p>
          ))}
      </details>
    </section>
  )
}

export function ServerNetworks({ hosts, samples }) {
  return (
    <div className="server-networks">
      {hosts.length ? (
        hosts.map((host) => (
          <HostNetworks
            key={host.id}
            host={host}
            network={
              samples?.find((s) => s.node_id === host.hostNodeId)?.metrics
                ?.network
            }
          />
        ))
      ) : (
        <p>{tr('No Docker environment detected.')}</p>
      )}
    </div>
  )
}
