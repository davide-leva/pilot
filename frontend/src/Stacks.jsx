import React, { useState } from 'react'
import { Button, Badge, EmptyState, Input } from '@avel/ui'
import {
  Layers,
  ChevronRight,
  ArrowLeft,
  Play,
  Square,
  RefreshCw,
  Download,
} from 'lucide-react'
import { containerAction, demo } from './api'
import { groupStacks, targets } from './operations'
import { containerRow, bytes, percent } from './dockerData'
import { dependencies } from './management'
import { DockerControls } from './DockerControls'
import { Confirm } from './Overview'

const actions = {
  start: ['Avvia', Play],
  stop: ['Arresta', Square],
  restart: ['Riavvia', RefreshCw],
  update: ['Aggiorna immagini', Download],
}
export function Stacks({ host, rows, services, selected, refresh, loading }) {
  const [query, search] = useState(''),
    [action, setAction] = useState(''),
    [report, setReport] = useState([]),
    [progress, setProgress] = useState('')
  const stacks = groupStacks(rows)
  const base = '#/docker/stacks/' + host.id
  const stack = stacks.find((s) => encodeURIComponent(s.name) === selected)
  if (!selected)
    return (
      <section className="panel stacks">
        <div className="toolbar">
          <h2>Stack · {host.name}</h2>
          <div className="search">
            <Input
              type="search"
              aria-label="Cerca stack"
              placeholder="Cerca stack…"
              value={query}
              onValueChange={search}
            />
          </div>
        </div>
        {stacks
          .filter((s) => s.name.toLowerCase().includes(query.toLowerCase()))
          .map((s) => {
            const active = s.containers.filter(
              (c) => c.state === 'running',
            ).length
            const updates = targets(s, 'update').length
            return (
              <a
                key={s.name}
                className="summary-line"
                href={base + '/' + encodeURIComponent(s.name)}
              >
                <Layers />
                <strong>{s.name}</strong>
                {updates > 0 && (
                  <Badge tone="info">{updates} da aggiornare</Badge>
                )}
                <Badge
                  tone={
                    active === s.containers.length
                      ? 'success'
                      : active
                        ? 'warning'
                        : 'neutral'
                  }
                >
                  {active} / {s.containers.length} attivi
                </Badge>
                <ChevronRight />
              </a>
            )
          })}
        {!stacks.some((s) =>
          s.name.toLowerCase().includes(query.toLowerCase()),
        ) && <EmptyState title="Nessuno stack trovato" />}
      </section>
    )
  if (!stack)
    return (
      <EmptyState
        title="Stack non trovato"
        actions={<a href={base}>Torna agli stack</a>}
      />
    )
  const affected = targets(stack, action)
  const members = stack.containers.map((c) => containerRow(host, c, services))
  const linked = services?.filter(
    (s) =>
      (s.docker_env_id === host.id &&
        s.docker_container_id &&
        members.some((m) => m.id.startsWith(s.docker_container_id))) ||
      members.some((m) => m.ports.some((p) => p.links?.includes(s))),
  )
  const paths = [
    ...new Set(
      stack.containers
        .map((c) => c.labels['com.docker.compose.project.config_files'])
        .filter(Boolean),
    ),
  ]
  async function run() {
    const results = []
    for (const c of affected) {
      setProgress(results.length + 1 + ' / ' + affected.length)
      const name = c.names?.[0]?.replace(/^\//, '') || c.id
      try {
        await containerAction(host, c, action)
        results.push({
          name,
          message:
            action === 'update' && !demo
              ? 'Aggiornamento accodato'
              : 'Completato',
        })
      } catch (error) {
        results.push({ name, message: error.message, failed: true })
      }
    }
    setProgress('')
    setReport(results)
    refresh()
  }
  return (
    <div className="stack-detail">
      <a href={base} className="back">
        <ArrowLeft />
        Tutti gli stack
      </a>
      <div className="panel service-intro">
        <div>
          <h2>{stack.name}</h2>
          {demo && (
            <a className="host-link" href="#/deployment/projects">
              Progetti e revisioni
            </a>
          )}
          <p>
            {host.name} · {members.length} container
          </p>
          {paths.map((p) => (
            <small key={p}>{p}</small>
          ))}
        </div>
        <div className="line">
          {!demo && (
            <DockerControls
              host={host}
              stack={stack.name}
              rows={stack.containers}
              loading={loading}
            />
          )}
          {demo &&
            Object.entries(actions).map(([key, [label, Icon]]) => (
              <Button
                key={key}
                variant="secondary"
                disabled={loading || !targets(stack, key).length}
                onClick={() => setAction(key)}
              >
                <Icon />
                {label}
              </Button>
            ))}
        </div>
      </div>
      {report.length > 0 && (
        <details
          className="panel action-report"
          open={report.some((r) => r.failed)}
        >
          <summary>
            {report.length} {report.length === 1 ? 'operazione' : 'operazioni'}{' '}
            · {report.filter((r) => r.failed).length} errori
          </summary>
          {report.map((r) => (
            <div key={r.name} className="summary-line">
              {r.name}
              <strong>{r.message}</strong>
            </div>
          ))}
        </details>
      )}
      <section className="panel stacks">
        <div className="toolbar">
          <h2>Container</h2>
        </div>
        {members.map((m) => (
          <a
            className="summary-line"
            key={m.id}
            href={'#/docker/container/' + host.id + '/' + m.id}
          >
            <strong>
              {m.name}
              <small>{m.image}</small>
            </strong>
            <span>
              {percent(m.cpu)} CPU · {bytes(m.ram)}
            </span>
            <Badge tone={m.rawState === 'running' ? 'success' : 'neutral'}>
              {m.state}
            </Badge>
            <ChevronRight />
          </a>
        ))}
      </section>
      <section className="panel stacks">
        <div className="toolbar">
          <h2>Servizi esposti</h2>
        </div>
        {linked?.length ? (
          linked.map((s) => (
            <a className="summary-line" key={s.id} href={'#/services/' + s.id}>
              <strong>{s.name}</strong>
              <span>{s.domain}</span>
              <ChevronRight />
            </a>
          ))
        ) : (
          <p>
            {services ? 'Nessun servizio esposto' : 'Servizi non disponibili'}
          </p>
        )}
      </section>
      {action && (
        <Confirm
          title={actions[action][0] + ' · ' + stack.name}
          description={
            'Host ' +
            host.name +
            ' · ' +
            affected.length +
            ' container su ' +
            members.length +
            '. I comandi vengono inviati in sequenza. ' +
            (action === 'update'
              ? 'Sono incluse solo le immagini con aggiornamento disponibile. '
              : '') +
            (action === 'stop' || action === 'restart' || action === 'update'
              ? 'I servizi associati potrebbero diventare irraggiungibili.'
              : '')
          }
          action={actions[action][0]}
          close={() => setAction('')}
          run={run}
        >
          {demo &&
            dependencies({ ...stack, host }).map((g) => (
              <p key={g.ref}>
                Rete condivisa · {g.ref} →{' '}
                {g.members.map((c) => c.id).join(', ')}. Arrestando il
                proprietario si sospendono anche i dipendenti degli altri stack.
              </p>
            ))}
          <div className="confirm-list">
            {affected.map((c) => (
              <div key={c.id}>{c.names?.[0] || c.id}</div>
            ))}
          </div>
          {progress && <p role="status">{progress}</p>}
        </Confirm>
      )}
    </div>
  )
}
