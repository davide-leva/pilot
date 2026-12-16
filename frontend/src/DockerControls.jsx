import React, { useEffect, useState } from 'react'
import { Alert, Button, Badge } from '@avel/ui'
import { Play, Square, RefreshCw } from 'lucide-react'
import { containers, prepareDocker } from './api'
import { sharedNetworks } from './management'
import { targets } from './operations'

const commands = [
  ['start', 'Avvia', Play],
  ['stop', 'Arresta', Square],
  ['restart', 'Riavvia', RefreshCw],
]

export function DockerControls({ host, rows, stack, loading }) {
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  async function prepare(action) {
    setPending(true)
    setError('')
    try {
      const plan = await prepareDocker(
        host.hostNodeId,
        action,
        stack ? { stack } : { container: rows[0].id },
      )
      location.hash = '/operations/' + host.hostNodeId + '/' + plan.id
    } catch (e) {
      setError(e.message)
    } finally {
      setPending(false)
    }
  }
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
            onClick={() => prepare(key)}
          >
            <Icon />
            {label}
          </Button>
        ))}
      </div>
      <small>Il comando richiede la conferma del piano.</small>
      {error && <Alert tone="danger">{error}</Alert>}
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
        <Alert tone="warning">Inventario non aggiornato</Alert>
      )}
      {!result ? (
        <p>Caricamento…</p>
      ) : result.error ? (
        <Alert tone="danger">{result.error}</Alert>
      ) : !groups.length ? (
        <p>Nessun namespace condiviso rilevato.</p>
      ) : (
        groups.map(({ owner, ref, members }) => (
          <article className="plan-event" key={members[0].id}>
            {owner ? (
              <div className="plan-row">
                <h3>
                  Proprietario · <ContainerLink host={host} c={owner} />
                </h3>
                <Badge tone={owner.state === 'running' ? 'success' : 'warning'}>
                  {owner.state}
                </Badge>
              </div>
            ) : (
              <Alert tone="warning">
                Proprietario non identificato · {ref}
              </Alert>
            )}
            {members.map((c) => (
              <p key={c.id}>
                Utilizzatore · <ContainerLink host={host} c={c} /> · {c.state}
              </p>
            ))}
            {owner && (
              <>
                <h4>Pubblicazioni del proprietario</h4>
                {owner.ports?.some((p) => p.published) ? (
                  owner.ports
                    .filter((p) => p.published)
                    .map((p, i) => (
                      <p key={i}>
                        {endpoint(p.ip, p.public_port)} → {p.private_port}/
                        {p.type} · Applicazione da verificare
                      </p>
                    ))
                ) : (
                  <p>Nessuna porta pubblicata.</p>
                )}
              </>
            )}
          </article>
        ))
      )}
      <details>
        <summary>
          Socket in ascolto sull’host ·{' '}
          {network?.listeners_available ? listeners.length : 'non disponibili'}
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
        <p>Nessun ambiente Docker rilevato.</p>
      )}
    </div>
  )
}
