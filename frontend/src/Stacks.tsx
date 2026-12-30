import { tr } from './i18n.ts'
import React, { useState } from 'react'
import { Badge, EmptyState, Input } from '@avel/ui'
import { Layers, ChevronRight, ArrowLeft } from 'lucide-react'
import { groupStacks, targets } from './operations'
import { containerRow, bytes, percent } from './dockerData'
import { DockerControls } from './DockerControls'
export function Stacks({ host, rows, services, selected, loading }) {
  const [query, search] = useState('')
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
              aria-label={tr('Search stack')}
              placeholder={tr('Search stack…')}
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
                  <Badge tone="info">
                    {updates} {tr('to update')}
                  </Badge>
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
                  {active} / {s.containers.length} {tr('active [plural]')}
                </Badge>
                <ChevronRight />
              </a>
            )
          })}
        {!stacks.some((s) =>
          s.name.toLowerCase().includes(query.toLowerCase()),
        ) && <EmptyState title={tr('No stack found')} />}
      </section>
    )
  if (!stack)
    return (
      <EmptyState
        title={tr('Stack not found')}
        actions={<a href={base}>{tr('Back to stacks')}</a>}
      />
    )
  const members = stack.containers.map((c) => containerRow(host, c, services))
  const linked = services?.filter(
    (s) =>
      (s.docker_env_id === host.id &&
        s.docker_container_id &&
        members.some((m) => m.id.startsWith(s.docker_container_id))) ||
      members.some((m) => m.ports.some((p) => p.links?.includes(s))),
  )
  const paths = [
    ...new Set<string>(
      stack.containers
        .map((c) => c.labels['com.docker.compose.project.config_files'])
        .filter(Boolean),
    ),
  ]
  return (
    <div className="stack-detail">
      <a href={base} className="back">
        <ArrowLeft />
        {tr('All stacks')}
      </a>
      <div className="panel service-intro">
        <div>
          <h2>{stack.name}</h2>

          <p>
            {host.name} · {members.length} container
          </p>
          {paths.map((p) => (
            <small key={p}>{p}</small>
          ))}
        </div>
        <div className="line">
          <DockerControls
            host={host}
            stack={stack.name}
            rows={stack.containers}
            loading={loading}
          />
        </div>
      </div>
      <section className="panel stacks">
        <div className="toolbar">
          <h2>{tr('Container')}</h2>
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
          <h2>{tr('Exposed services')}</h2>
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
            {services ? tr('No exposed service') : tr('Services not available')}
          </p>
        )}
      </section>
    </div>
  )
}
