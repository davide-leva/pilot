import { providerNames } from './providers.ts'
import { tr } from './i18n.ts'
import React, { useState } from 'react'
import {
  Alert,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import {
  Server,
  Container,
  Globe,
  ShieldCheck,
  ArrowRight,
  Network,
  Workflow,
  ChevronRight,
} from 'lucide-react'
import { serviceTarget, states, names } from './operations'
import { address, bytes, percent } from './dockerData'
import { Artwork } from './Artwork'
import './overview.css'
export function Status({ value }) {
  return (
    <Badge dot tone={value[1]}>
      {value[0]}
    </Badge>
  )
}
export function Confirm({
  title,
  description,
  action,
  run,
  close,
  children,
}: {
  title: React.ReactNode
  description: React.ReactNode
  action: React.ReactNode
  run: () => unknown
  close: () => void
  children?: React.ReactNode
}) {
  const [busy, setBusy] = useState(false),
    [error, fail] = useState('')
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) close()
      }}
    >
      <DialogContent>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
        {children}
        {error && <Alert tone="danger">{error}</Alert>}
        <footer>
          <Button variant="secondary" disabled={busy} onClick={close}>
            {tr('Cancel')}
          </Button>
          <Button
            disabled={busy}
            onClick={async () => {
              setBusy(true)
              try {
                await run()
                close()
              } catch (e) {
                fail(e.message)
                setBusy(false)
              }
            }}
          >
            {busy ? tr('Operation in progress…') : action}
          </Button>
        </footer>
      </DialogContent>
    </Dialog>
  )
}
export function Metric({
  title,
  count,
  caption,
  kind,
  href,
  containers,
  style,
}: {
  title: string
  count: React.ReactNode
  caption: React.ReactNode
  kind: string
  href: string
  containers?: number
  style?: React.CSSProperties
}) {
  return (
    <a className={'panel ' + kind} href={href} style={style}>
      <Artwork kind={kind} containerCount={containers} id={'summary-' + kind} />
      <span>{title}</span>
      <strong>{count}</strong>
      <small>{caption}</small>
    </a>
  )
}
function stackLink(host, c) {
  const stack = c.labels?.['com.docker.compose.project']
  return stack
    ? '#/docker/stacks/' + host.id + '/' + encodeURIComponent(stack)
    : '#/docker/container/' + host.id + '/' + c.id
}
export function ServiceDependencies({
  service: s,
  rows,
  hosts,
  checks,
  children,
}) {
  const [selected, choose] = useState(null)
  const { host, container: c } = serviceTarget(s, hosts)
  const stack = c?.labels?.['com.docker.compose.project']
  const resources = rows.filter((r) => r.service?.id === s.id)
  const chain = resources.map((r) => ({
    title: providerNames[r.provider] || names[r.kind],
    icon: {
      records: Globe,
      routes: Network,
      certs: ShieldCheck,
    }[r.kind],
    label:
      r.kind === 'records'
        ? r.found?.value
        : r.kind === 'routes'
          ? r.found?.upstream
          : r.found?.domain,
    status:
      r.state === 'ok'
        ? [
            {
              records: tr('Synchronized'),
              routes: tr('Synchronized'),
              certs: tr('Valid'),
            }[r.kind],
            'success',
          ]
        : states[r.state],
    details: [
      [tr('Provisional configuration'), r.desired],
      [tr('Detected on the provider'), r.actual],
      ['Provider', r.kind === 'records' ? providerNames[r.provider] || 'DNS' : 'Nginx Proxy Manager'],
    ],
    href:
      r.found &&
      '#/resources/' +
        r.kind +
        '?q=' +
        encodeURIComponent(
          (r.kind === 'records' ? r.found.name : r.found.domain) || s.domain,
        ),
  }))
  if (host || s.docker_env_id)
    chain.push({
      title: 'Host',
      icon: Server,
      label: host?.name,
      status: host?.stats
        ? [
            host.stats.reachable ? 'Online' : 'Offline',
            host.stats.reachable ? 'success' : 'danger',
          ]
        : states.unknown,
      details: [
        [tr('Address'), host && address(host)],
        ['Container', host?.stats?.num_containers],
      ],
      href: host && '#/docker/host/' + host.id,
    })
  if (c || s.docker_container_id)
    chain.push({
      title: 'Container',
      icon: Container,
      label: (c?.names?.[0] || s.docker_name)?.replace(/^\//, ''),
      status: c
        ? c.state === 'running'
          ? [tr('Active'), 'success']
          : [c.state, 'danger']
        : host?.containers
          ? states.missing
          : states.unknown,
      details: [
        [tr('Image'), c?.image],
        ['Stack', stack],
        ['CPU', percent(c?.stats?.cpu_usage)],
        [tr('Memory'), bytes(c?.stats?.ram_usage)],
      ],
      href: c && '#/docker/container/' + host.id + '/' + c.id,
    })
  const active =
    chain.find((node) => node.title === selected) ||
    chain.find((n) => ['warning', 'danger'].includes(n.status[1])) ||
    chain[0]
  return (
    <>
      <section className="panel dependencies">
        <h2 className="service-card-title">
          <Workflow aria-hidden="true" />
          {tr('Dependencies')}
        </h2>
        <div className="dependency-flow">
          {chain.map(({ title, status, icon: Icon, label }, i) => (
            <button
              key={title}
              aria-pressed={active === chain[i]}
              onClick={() => choose(title)}
            >
              <Icon />
              <strong>{title}</strong>
              <span>{label || '—'}</span>
              <Status value={status} />
            </button>
          ))}
        </div>
        {!chain.length && (
          <p>{tr('Service disabled without active dependencies.')}</p>
        )}
      </section>
      {checks}
      <div className="overview-grid">
        {active && (
          <section className="panel">
            <div className="line">
              <h2 className="service-card-title">
                <active.icon aria-hidden="true" />
                {active.title}
              </h2>
              {active.href && (
                <a className="host-link" href={active.href}>
                  {tr('Open')} <ArrowRight />
                </a>
              )}
            </div>
            {active.details.map(([key, value]) => (
              <div className="summary-line" key={key}>
                <span>{key}</span>
                <strong>{value ?? '—'}</strong>
              </div>
            ))}
          </section>
        )}
        <section className="panel">
          <div className="line">
            <h2 className="service-card-title">
              <Globe aria-hidden="true" />
              {tr('Exposure')}
            </h2>
          </div>
          {[
            [tr('Destination'), s.upstream],
            ['TLS', s.tls ? tr('Active') : tr('Disabled')],
            ['WebSocket', s.websocket ? tr('Active') : tr('Disabled')],
          ].map(([label, value]) => (
            <div key={label} className="summary-line">
              <span>{label}</span>
              <strong>{value}</strong>
            </div>
          ))}
          {stack && (
            <a className="summary-line" href={stackLink(host, c)}>
              <span>Stack</span>
              <strong>{stack}</strong>
              <ChevronRight />
            </a>
          )}
          {children}
        </section>
      </div>
    </>
  )
}
