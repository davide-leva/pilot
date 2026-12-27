import { commands } from './activity.js'
import { tr, locale } from './i18n.js'
import React, { useState } from 'react'
import {
  Alert,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import { decidePlan, prepareCheck, rejectReview } from './api'
import { Review } from './Review'
import './operations.css'

export { commands }

export function OperationDecision({ plan, dialog = false, onDone }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [done, setDone] = useState(false)
  async function submit(action, cancel = false) {
    if (busy || done) return
    setBusy(true)
    setError('')
    try {
      await action()
      setDone(true)
      onDone?.(cancel)
    } catch (e) {
      setError(e.message)
    } finally {
      setBusy(false)
    }
  }
  const cancel = () =>
    submit(
      () => (plan.scope ? rejectReview(plan.id) : decidePlan(plan, true)),
      true,
    )
  const title = [
    commands[plan.action] || tr('Confirm operation'),
    plan.hostname,
    plan.docker?.stack,
  ]
    .filter(Boolean)
    .join(' · ')
  const content = (
    <div className="operation-decision">
      {error && <Alert tone="danger">{error}</Alert>}
      {done ? (
        <small>{tr('Response registered. Update in progress…')}</small>
      ) : plan.scope ? (
        <Review review={plan} busy={busy} submit={submit} />
      ) : (
        <>
          {!dialog && <strong>{title}</strong>}
          {plan.docker ? (
            <>
              {plan.docker.update && (
                <div>
                  <strong>{plan.docker.update.image}</strong>
                  <p>
                    {plan.docker.update.current} → {plan.docker.update.digest}
                  </p>
                  {plan.docker.update.dependents?.map((d) => (
                    <p key={d.id}>
                      {tr('Shared network ·')} {d.name} ·{' '}
                      {d.state === 'running'
                        ? tr('Stop and restart')
                        : tr('Stay stopped')}
                    </p>
                  ))}
                </div>
              )}
              <ol>
                {plan.docker.steps.map((step) => (
                  <li key={step.id}>
                    {step.name} · {step.id.slice(0, 12)} · {step.state}
                    {step.owner &&
                      ' ' + tr('· Network of') + ' ' + step.owner.slice(0, 12)}
                  </li>
                ))}
              </ol>
              <p>
                {tr('The containers will be managed in the order indicated.')}
              </p>
            </>
          ) : (
            <p>
              {tr(
                'Pilot will control the identity, address and interfaces of the host without changing its configuration.',
              )}
            </p>
          )}
          {plan.expires_at && (
            <small>
              {tr('Expires at')}{' '}
              {new Date(plan.expires_at).toLocaleTimeString(locale)}
            </small>
          )}
          <div className="actions">
            <Button disabled={busy} variant="secondary" onClick={cancel}>
              {tr('Cancel')}
            </Button>
            <Button
              disabled={busy}
              onClick={() => submit(() => decidePlan(plan))}
            >
              {tr('Confirm')}
            </Button>
          </div>
        </>
      )}
    </div>
  )
  if (!dialog) return content
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) {
          if (error) onDone(true)
          else cancel()
        }
      }}
    >
      <DialogContent
        style={{
          maxWidth: 'min(480px,94vw)',
          maxHeight: '85dvh',
          overflowY: 'auto',
        }}
      >
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>
          {tr('Check the destination before proceeding.')}
        </DialogDescription>
        {content}
      </DialogContent>
    </Dialog>
  )
}

export function useOperationDialog() {
  const [plan, setPlan] = useState(null)
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const [queued, setQueued] = useState(null)
  async function prepare(request, hostname, action) {
    setPending(true)
    setError('')
    setQueued(null)
    try {
      setPlan({ ...(await request()), hostname, action })
    } catch (e) {
      setError(e.message)
    } finally {
      setPending(false)
    }
  }
  return {
    pending: pending || !!plan,
    prepare,
    feedback: (
      <>
        {plan && (
          <OperationDecision
            dialog
            plan={plan}
            onDone={(cancel) => {
              if (!cancel) setQueued(plan.id)
              setPlan(null)
            }}
          />
        )}
        {error && <Alert tone="danger">{error}</Alert>}
        {queued && (
          <a className="host-link" href={'#/operations/job/' + queued}>
            {tr('Request sent · View activity')}
          </a>
        )}
      </>
    ),
  }
}
export function InventoryCheck({ host }) {
  const { prepare, pending, feedback } = useOperationDialog()
  return (
    <>
      <Button
        disabled={pending}
        variant="secondary"
        onClick={() =>
          prepare(
            () => prepareCheck(Number(host.id)),
            host.hostname || host.name,
            'host.inventory.check',
          )
        }
      >
        {tr('Check inventory')}
      </Button>
      {feedback}
    </>
  )
}
