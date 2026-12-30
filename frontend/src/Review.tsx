import { tr, locale } from './i18n.ts'
import React from 'react'
import { Button, Badge } from '@avel/ui'
import {
  changeResource,
  confirmProvider,
  deployProject,
  rejectReview,
} from './api'

function Changes({ changes }) {
  return changes?.map((change) => (
    <p key={change.field}>
      {change.field} · {change.actual} → <strong>{change.expected}</strong>
    </p>
  ))
}

const resources = {
  routes: 'Proxy',
  locations: tr('Path'),
  redirects: 'Redirect',
  streams: 'Stream',
  certs: tr('Certificate'),
  records: 'DNS',
}

function ResourcePreview({ preview }) {
  const { item, kind, action } = preview
  return (
    <>
      {item.key && (
        <p>
          {tr('Provider ID ·')} <code>{item.key}</code>
        </p>
      )}
      {kind === 'records' && (
        <p>
          {item.record_type} → <code>{item.value}</code>
        </p>
      )}
      {kind === 'certs' && (
        <p>
          {tr('Certificate through DNS-01')}
          {item.expires_at
            ? ' ' +
              tr('· expiry') +
              ' ' +
              new Date(item.expires_at).toLocaleDateString(locale)
            : ''}
        </p>
      )}
      {item.upstream && (
        <p>
          <strong>
            {item.listen || item.domain}
            {item.path}
          </strong>{' '}
          → <code>{item.upstream}</code>
        </p>
      )}
      {kind === 'streams' && (
        <p>
          {tr('Protocol')} {item.protocol.toUpperCase()}
        </p>
      )}
      {kind === 'redirects' && (
        <p>
          HTTP {item.code} ·{' '}
          {item.preserve ? tr('Keep track') : tr('Replace path')}
        </p>
      )}
      {['routes', 'redirects'].includes(kind) && (
        <p>
          {item.tls ? 'HTTPS' : 'HTTP'}
          {kind === 'routes' &&
            (item.websocket
              ? ' ' + tr('· WebSocket active')
              : ' ' + tr('· WebSocket disabled'))}
        </p>
      )}
      {action === 'delete' && (
        <strong>
          {tr(
            'The resource will be eliminated by the provider. Traffic may stop.',
          )}
        </strong>
      )}
    </>
  )
}

export interface ReviewPlan {
  id: string
  scope: string
  state: string
  resource: string
  client: string
  job_id?: string
  expires_at: string
  preview: {
    action?: string
    kind?: string
    item?: {
      record_type?: string
      value?: string
      ttl?: number
      proxied?: boolean
    }
    host?: string
    stack?: string
    run?: number
    sha?: string
    before?: string
    target?: string
    resources?: {
      change: { kind: string; status: string; changes: object[] }
    }[]
    irreversible?: boolean
    rollback?: boolean
    changes?: object[]
  }
}

export function Review({
  review,
  submit,
  busy = false,
  selected = false,
}: {
  review: ReviewPlan
  submit?: (action: () => Promise<unknown>) => void
  busy?: boolean
  selected?: boolean
}) {
  const { id, scope, resource, preview, state } = review
  const createDNS = scope === 'dns:plan' && preview?.action === 'create'
  const mutation = Boolean(preview?.item && preview?.action)
  const verb = {
    create: tr('Create'),
    renew: tr('Renew'),
    delete: tr('Delete'),
  }[preview?.action]
  const label =
    resources[preview?.kind] || (scope === 'dns:plan' ? 'DNS' : 'Proxy')
  const record = createDNS && preview.item
  const deploy = scope === 'deploy:plan'
  return (
    <article className="panel plan" style={{ overflowWrap: 'anywhere' }}>
      {selected && (
        <strong className="server-note">{tr('Selected plan')}</strong>
      )}
      <div className="plan-row">
        <h2>
          {deploy ? 'Deploy' : label} · {resource}
        </h2>
        <Badge>
          {state === 'planned' ? tr('Awaiting confirmation') : state}
        </Badge>
      </div>
      <p>
        {tr('Proposed by')} {review.client} · {id.slice(0, 8)}{' '}
        {review.job_id && ' ' + tr('· Job #') + review.job_id}
      </p>
      {createDNS ? (
        <>
          <p>
            {tr('New record')} <strong>{record.record_type}</strong> →{' '}
            <code>{record.value}</code>
          </p>
          <p>
            TTL {record.ttl === 1 ? tr('automatic') : record.ttl + ' s'} ·{' '}
            {record.proxied ? 'Proxy Cloudflare' : tr('DNS only')}
          </p>
          {!record.proxied && (
            <p>
              {tr(
                'The value will be visible in the public DNS responses of Cloudflare.',
              )}
            </p>
          )}
        </>
      ) : mutation ? (
        <ResourcePreview preview={preview} />
      ) : deploy ? (
        <>
          <p>
            {preview.host} · {preview.stack} {tr('· Build #')}
            {preview.run} · {preview.sha}
          </p>
          <p>
            {preview.before || tr('First installation')} → {preview.target}
          </p>
          {preview.resources?.map((step) => (
            <div key={step.change.kind}>
              <strong>
                {step.change.kind} · {step.change.status}
              </strong>
              <Changes changes={step.change.changes} />
            </div>
          ))}
          <p>
            {preview.irreversible
              ? tr('Irreversible migration.')
              : preview.rollback
                ? tr(
                    'Restoration subordinated to the availability of a healthy release.',
                  )
                : tr('Manual recovery.')}
          </p>
        </>
      ) : (
        <>
          <Changes changes={preview.changes} />
          <p>
            {tr(
              'The change can stop traffic. Pilot rereads the provider to check the result.',
            )}
          </p>
        </>
      )}
      {state === 'planned' && submit && (
        <>
          <p>
            {tr('Expires on')}{' '}
            {new Date(review.expires_at).toLocaleString(locale)}
          </p>
          <div className="plan-row">
            <Button
              variant="secondary"
              disabled={busy}
              onClick={() => submit(() => rejectReview(id))}
            >
              {tr('Reject')}
            </Button>
            <Button
              disabled={busy}
              onClick={() =>
                submit(() =>
                  deploy
                    ? deployProject(resource, { id })
                    : mutation
                      ? changeResource({ id })
                      : confirmProvider(id),
                )
              }
            >
              {createDNS
                ? tr('Create record')
                : mutation
                  ? verb + ' ' + label.toLowerCase()
                  : deploy
                    ? tr('Confirm deployment')
                    : tr('Confirm change')}
            </Button>
          </div>
        </>
      )}
    </article>
  )
}
