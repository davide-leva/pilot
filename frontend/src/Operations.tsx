import { activityMessage, pveResource } from './activity.ts'
import { tr, locale } from './i18n.ts'
import React, { useEffect, useState } from 'react'
import { Alert, Badge, Input } from '@avel/ui'
import { Picker } from './Picker'
import { OperationDecision, commands } from './OperationDecision'
import { Review } from './Review'
import { operations, reviews, activityHistory } from './api'
import './operations.css'
const states = {
  recorded: tr('Registered'),
  healthy: tr('Healthy release'),
  rolled_back: tr('Restored'),
  manual: tr('Requested intervention'),
  stale: tr('Invalid'),
  blocked: tr('Blocked'),
  superseded: tr('Passed'),
  queued: tr('Queued'),
  running: tr('In progress'),
  retrying: tr('New attempt'),
  verified: tr('Verified'),
  completed: tr('Completed'),
  cancelled: tr('Canceled'),
  expired: tr('Expired'),
  obsolete: tr('Outdated'),
  failed: tr('Failed'),
}
const stepResults = {
  removed: tr('Verified removal'),
  completed: tr('Verified'),
  unknown: tr('Needs review'),
  failed: tr('Failed'),
}

const kinds = {
  pve: 'Proxmox VE',
  docker: 'Docker',
  inventory: tr('Inventory'),
  deploy: tr('Deployment'),
  catalog: tr('Catalog'),
  console: tr('AI console'),
  dns: 'DNS',
  proxy: 'Proxy',
}
const date = (value) => new Date(value).toLocaleString(locale)
const active = (p) =>
  ['queued', 'running', 'retrying'].includes(p.state) ||
  (p.state === 'verified' && !!p.action)
const title = (p) =>
  [
    commands[p.action] || p.resource,
    p.hostname,
    p.docker?.stack || p.stack,
    p.docker?.steps?.length === 1 && !p.docker.stack && p.docker.steps[0].name,
  ]
    .filter(Boolean)
    .join(' · ')
const tone = (p) =>
  active(p)
    ? 'warning'
    : ['completed', 'healthy', 'verified'].includes(p.state)
      ? 'success'
      : ['failed', 'manual', 'blocked'].includes(p.state)
        ? 'danger'
        : 'neutral'

export function Operations({ planId }) {
  const [rows, setRows] = useState(null)
  const [proposal, setProposal] = useState(null)
  const [error, setError] = useState('')
  const [query, search] = useState('')
  const [kind, select] = useState('')
  const [state, filter] = useState('')
  useEffect(() => {
    let live = true,
      timer
    async function read() {
      let delay = 8000
      try {
        const [items, other, history] = await Promise.all([
          operations(),
          reviews(),
          activityHistory(),
        ])
        if (!live) return
        const all = [
          ...items.map((p) => ({
            ...p,
            kind: p.docker ? 'docker' : 'inventory',
          })),
          ...other.map((p) => ({ ...p, kind: p.scope.split(':')[0] })),
        ]
        setProposal(
          all.find(
            (p) =>
              p.id === planId &&
              p.state === 'planned' &&
              (p.client || p.proposed_by)?.startsWith('mcp/'),
          ),
        )
        const list = [
          ...history,
          ...all.filter(
            (p) =>
              p.state !== 'planned' &&
              (p.kind !== 'deploy' || !history.some((h) => h.id === p.id)),
          ),
        ]
        list.sort(
          (a, b) =>
            Number(b.id === planId) - Number(a.id === planId) ||
            Date.parse(b.created_at) - Date.parse(a.created_at),
        )
        setRows(
          list.map((p) => ({
            ...p,
            resource: ['catalog', 'console'].includes(p.kind)
              ? kinds[p.kind]
              : p.kind === 'pve'
                ? pveResource(p.resource)
                : p.resource,
            message: activityMessage(p.message, p.kind),
            events: p.events?.map((event) => ({
              ...event,
              message: activityMessage(event.message, p.kind),
            })),
          })),
        )
        setError('')
        if (list.some(active)) delay = 1500
      } catch (e) {
        if (live) setError(e.message)
      } finally {
        if (live) timer = setTimeout(read, delay)
      }
    }
    read()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [planId])
  const visible = rows?.filter(
    (p) =>
      (!kind || p.kind === kind) &&
      (!state || p.state === state) &&
      [
        title(p),
        p.message,
        p.events?.map((event) => event.message),
        p.job_id,
        p.id,
        p.build,
        p.proposed_by,
        p.docker?.steps?.map((s) => s.name),
      ]
        .join(' ')
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  )
  return (
    <main className="wrap plans">
      <div className="heading">
        <div>
          <h1>{tr('Activity')}</h1>
          <p>
            {tr('Recent operations and outcomes for your hosts and services.')}
          </p>
        </div>
      </div>
      <section className="panel plan">
        <div className="activity-filters">
          <Input
            aria-label={tr('Search activity')}
            placeholder={tr('Search host, service or job')}
            value={query}
            onValueChange={search}
          />
          <Picker
            aria-label={tr('Type of activity')}
            options={[['', tr('All types')], ...Object.entries(kinds)]}
            value={kind}
            onValueChange={select}
          />
          <Picker
            aria-label={tr('Activity status')}
            options={[
              ['', tr('All states')],
              ...[...new Set<string>(rows?.map((p) => p.state))].map((k) => [
                k,
                states[k] || k,
              ]),
            ]}
            value={state}
            onValueChange={filter}
          />
        </div>
        {error && <Alert tone="danger">{error}</Alert>}
        {!rows && !error && <p>{tr('Loading…')}</p>}
        {visible?.length === 0 && (
          <p>
            {rows.length
              ? tr('No activity corresponds to filters.')
              : tr('No recent activity.')}
          </p>
        )}
        {visible?.map((p) => (
          <Activity key={p.id} p={p} selected={p.id === planId} />
        ))}
      </section>
      {proposal && (
        <OperationDecision
          dialog
          plan={proposal}
          onDone={() => {
            setProposal(null)
            location.hash = '/operations'
          }}
        />
      )}
    </main>
  )
}

function Activity({ p, selected }) {
  const running = active(p)
  return (
    <details className="activity-entry" open={selected || undefined}>
      <summary>
        <span className="activity-title">
          <strong>{title(p)}</strong>
          <small>
            {date(p.created_at)} · {kinds[p.kind]}
            {p.job_id && ' ' + tr('· Job #') + p.job_id}
            {p.build && ' ' + tr('· Build #') + p.build}
            {p.proposed_by && ' · ' + p.proposed_by}
          </small>
          {p.message && <span>{p.message}</span>}
        </span>
        <Badge tone={tone(p)}>{states[p.state] || p.state}</Badge>
      </summary>
      <div className="activity-body">
        {p.scope ? (
          <Review review={p} />
        ) : (
          <small>
            {tr('Reference')} {p.id}
            {p.attempt > 0 && ' ' + tr('· Attempt') + ' ' + p.attempt}
          </small>
        )}
        {p.host_id && (
          <p>
            {tr('Host #')}
            {p.host_id} · {p.address || tr('IP not available')} · {p.interfaces}{' '}
            {tr('· interfaces')} {p.agent_version}
          </p>
        )}
        {running && p.progress != null && (
          <progress aria-label={tr('Progress')} max="100" value={p.progress} />
        )}
        {p.state === 'completed' &&
          ['docker.start', 'docker.restart', 'docker.update'].includes(
            p.action,
          ) &&
          (p.checks?.length ? (
            p.checks.map((c) => (
              <Alert
                key={c.service_id}
                title={c.name}
                tone={c.status === 'up' ? 'success' : 'warning'}
              >
                {c.status === 'up'
                  ? tr('Service reached after the job.')
                  : ['down', 'error'].includes(c.status)
                    ? tr(
                        'Job completed, unreachable service. Check logs and destination of the proxy.',
                      )
                    : c.status === 'unverified'
                      ? tr(
                          'No HTTP checks. Review the addresses allowed by the monitor.',
                        )
                      : c.status === 'maintenance'
                        ? tr('Maintenance service.')
                        : tr(
                            'Job completed. Waiting for an updated HTTP verification.',
                          )}
              </Alert>
            ))
          ) : (
            <p>
              {tr(
                'Verified Docker Status. No associated service for HTTP verification.',
              )}
            </p>
          ))}
        {p.docker?.update && (
          <div>
            <p>
              {p.docker.update.image} · {p.docker.update.current.slice(7, 19)} →{' '}
              {p.docker.update.digest.slice(7, 19)}
            </p>
            {p.docker.update.dependents?.map((d) => (
              <p key={d.id}>
                {tr('Shared network ·')} {d.name} ·{' '}
                {d.state === 'running'
                  ? tr('Stop and restart after network verification')
                  : tr('Stay stopped')}
              </p>
            ))}
          </div>
        )}
        {p.docker && (
          <ol>
            {p.docker.steps.map((step, i) => (
              <li className="plan-row" key={step.id}>
                <span>
                  {i + 1}. {step.name} · {step.id.slice(0, 12)}
                  {step.owner &&
                    ' ' + tr('· Network of') + ' ' + step.owner.slice(0, 12)}
                </span>
                <strong>
                  {stepResults[p.results[i]] ??
                    (running && p.dispatched_at && i === p.results.length
                      ? tr('In progress')
                      : running
                        ? tr('Pending')
                        : tr('Not performed'))}
                </strong>
              </li>
            ))}
          </ol>
        )}

        {p.events?.map((ev) => (
          <div key={ev.id} className="plan-event">
            <small>
              {date(ev.occurred_at)} · {ev.actor}
            </small>
            <span>{ev.message}</span>
          </div>
        ))}
      </div>
    </details>
  )
}
