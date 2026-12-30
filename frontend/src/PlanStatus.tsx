import { tr, locale } from './i18n.ts'
import React, { useEffect, useState } from 'react'
import { OperationDecision } from './OperationDecision'
import { Badge, Button } from '@avel/ui'
import { planStream } from './api'

export function usePlanStream(id) {
  const [plans, setPlans] = useState([])
  useEffect(() => {
    setPlans([])
    if (!id) return
    const controller = new AbortController()
    const { signal } = controller
    let retry
    async function connect() {
      try {
        const stream = await planStream(id, signal)
        let pending = ''
        for await (const chunk of stream.pipeThrough(new TextDecoderStream())) {
          if (signal.aborted) return
          const frames = (pending + chunk).split(/\r?\n\r?\n/)
          pending = frames.pop()
          for (const frame of frames) {
            if (frame.startsWith('data: ')) setPlans(JSON.parse(frame.slice(6)))
          }
        }
      } catch {
        // Reconnecting fetches a complete snapshot.
      }
      if (!signal.aborted) {
        setPlans(null)
        retry = setTimeout(connect, 3000)
      }
    }
    connect()
    return () => {
      controller.abort()
      clearTimeout(retry)
    }
  }, [id])
  return plans
}

const labels = {
  planned: tr('Awaiting confirmation'),
  queued: tr('Queued'),
  running: tr('In progress'),
  retrying: tr('New attempt'),
  verified: tr('Verified'),
  uncertain: tr('Uncertainty outcomes · verify the provider'),
  completed: tr('Job completed'),
  healthy: tr('Healthy release'),
  cancelled: tr('Canceled'),
  stale: tr('No longer valid'),
  obsolete: tr('Needs replanning'),
  expired: tr('Expired'),
  failed: tr('Failed'),
  rolled_back: tr('Recovery verified'),
  manual: tr('Requested intervention'),
  blocked: tr('Blocked'),
  superseded: tr('Passed'),
}
export function PlanStatus({
  plan,
  offline,
  canReview,
  send,
  busy,
  automatic,
}) {
  if (offline)
    return (
      <small>{tr('Interrupted connection. Recovery of plan status…')}</small>
    )
  if (!plan || (automatic && plan.state === 'planned')) return null
  return (
    <div className="ai-plan" role="status">
      <Badge
        tone={['failed', 'blocked'].includes(plan.state) ? 'danger' : 'info'}
      >
        {labels[plan.state] || plan.state}
      </Badge>
      {!canReview && plan.state === 'planned' && (
        <small>{tr('Select Operations to confirm here.')}</small>
      )}
      {canReview && plan.state === 'planned' && plan.review && (
        <OperationDecision plan={plan.review} />
      )}
      {plan.job_id && (
        <strong>
          {tr('Job #')}
          {plan.job_id}
        </strong>
      )}
      {plan.summary && (
        <section className="ai-outcome">
          <strong>{tr('Intervention outcome')}</strong>
          <p>{plan.summary}</p>
          <small>
            {tr('Verification of')}{' '}
            {new Date(plan.outcome.observed_at).toLocaleString(locale)}
          </small>
        </section>
      )}
      {plan.state === 'completed' &&
        ['docker.start', 'docker.restart', 'docker.update'].includes(
          plan.action,
        ) &&
        (plan.checks?.length ? (
          [
            <strong key="live">{tr('Current status')}</strong>,
            ...plan.checks.map((c) => (
              <p key={c.service_id}>
                <strong>{c.name}</strong> ·{' '}
                {c.status === 'up'
                  ? tr('Service reachable.')
                  : ['down', 'error'].includes(c.status)
                    ? tr('Unreachable service. Check logs and proxy.')
                    : c.status === 'unverified'
                      ? tr(
                          'No HTTP checks. Review the addresses allowed by the monitor.',
                        )
                      : c.status === 'maintenance'
                        ? tr('Maintenance service.')
                        : tr('HTTP verification pending up-to-date data.')}
                {send && c.status !== 'up' && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={busy}
                    onClick={() => send('/diagnose ' + c.service_id)}
                  >
                    {tr('Learn more')}
                  </Button>
                )}
              </p>
            )),
          ]
        ) : (
          <p>
            {tr(
              'No associated service. The accessibility remains to be checked.',
            )}
          </p>
        ))}
    </div>
  )
}
