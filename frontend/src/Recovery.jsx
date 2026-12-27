import { serverText, tr, locale } from './i18n.js'
import React, { useEffect, useState } from 'react'
import {
  Alert,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  FormField,
  Input,
} from '@avel/ui'
import { ShieldCheck } from 'lucide-react'
import { recoverySnapshot, recoveryChange } from './api'
import { Picker } from './Picker'

const outcomes = {
  recovered: tr('Confirmed availability'),
  failed: tr('Uncompleted startup'),
  cancelled: tr('Canceled'),
  unverified: tr('Availability to check'),
}
function Incident({ run }) {
  const { samples, host, logs, deployment, operation } = run.evidence
  const failures = samples.filter((s) => s.status === 'down').length
  const percent = (v) => (typeof v === 'number' ? Math.round(v) + '%' : 'n.d.')
  return (
    <details>
      <summary>
        {tr('Service #')}
        {run.service_id} · {new Date(run.created_at).toLocaleString(locale)} ·{' '}
        {outcomes[run.result] || tr('Verification in progress')}
      </summary>
      <p>
        {failures === samples.length
          ? tr(
              'The service does not respond. Check the network and process in the container.',
            )
          : failures
            ? tr('Service responses are intermittent.')
            : tr(
                'The service responds with server errors. Check the application and its dependencies.',
              )}
      </p>
      <p>
        {tr('HTTP Controls ·')}{' '}
        {samples
          .map((s) =>
            s.code ? s.code + ' (' + s.ms + ' ms)' : tr('no answer'),
          )
          .join(' → ')}
      </p>
      <p>
        {tr('Host #')}
        {run.host_id} · CPU {percent(host?.cpu)} · RAM {percent(host?.memory)}{' '}
        {tr('· Disk')} {percent(host?.disk)}
      </p>
      <p>
        {tr('Host logs of the last 10 minutes (up to 100 events) ·')}{' '}
        {logs
          ? Object.entries(logs)
              .map(([k, v]) => k + ' × ' + v)
              .join(', ') || tr('No event')
          : tr('Archive not available')}
      </p>
      <p>
        {tr('Changes in the previous 30 minutes ·')}{' '}
        {deployment
          ? 'Deploy ' +
            deployment.state +
            (' ' + tr('at') + ' ') +
            new Date(deployment.at).toLocaleTimeString(locale)
          : tr('No related deployment')}{' '}
        ·{' '}
        {operation
          ? operation.action + ' ' + operation.state
          : tr('No direct operation')}
      </p>
      <p>
        {tr('Plan')} {run.operation_id} · {run.state}
      </p>
    </details>
  )
}
export function Recovery() {
  const [data, setData] = useState(null),
    [error, setError] = useState(''),
    [open, setOpen] = useState(false),
    [busy, setBusy] = useState(false),
    [selection, select] = useState(''),
    [revision, refresh] = useState(0)
  useEffect(() => {
    let live = true,
      timer
    async function read() {
      try {
        const next = await recoverySnapshot()
        if (live) {
          setData(next)
          setError('')
        }
      } catch (e) {
        if (live) setError(e.message)
      } finally {
        if (live && !open) timer = setTimeout(read, 15000)
      }
    }
    if (!open) read()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [revision, open])
  const matches = (a, b) =>
    a.service_id === b.service_id &&
    a.container === b.container &&
    a.host_id === b.host_id &&
    a.target === b.target
  const targets =
    data?.targets.filter(
      (t) =>
        !data.rules.some(
          (r) =>
            r.service_id === t.service_id ||
            (r.container === t.container && r.host_id === t.host_id),
        ),
    ) || []
  const chosen = targets.find((t) => String(t.service_id) === selection)
  async function save(payload) {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await recoveryChange(payload)
      setOpen(false)
      refresh((v) => v + 1)
    } catch (e) {
      setError(e.message)
    } finally {
      setBusy(false)
    }
  }
  function submit(e) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const failures = Number(form.get('failures')),
      cooldown = Number(form.get('cooldown'))
    if (
      !Number.isInteger(failures) ||
      failures < 3 ||
      failures > 10 ||
      !Number.isInteger(cooldown) ||
      cooldown < 15 ||
      cooldown > 1440
    ) {
      setError(
        tr(
          'Indicates from 3 to 10 errors and a range from 15 to 1440 minutes.',
        ),
      )
      return
    }
    if (!chosen) return
    const { service_id, host_id, container, target } = chosen
    save({
      action: 'enable',
      service_id,
      host_id,
      container,
      target,
      failures,
      cooldown,
      channel: form.get('channel'),
    })
  }
  return (
    <section className="panel plan">
      <div className="plan-row">
        <h2>
          <ShieldCheck />
          {tr('Automatic recovery')}
        </h2>
        <Button
          disabled={!data || busy}
          onClick={() => {
            select(String(targets[0]?.service_id || ''))
            setError('')
            setOpen(true)
          }}
        >
          {tr('Configure Recovery')}
        </Button>
      </div>
      {!open && error && <Alert>{error}</Alert>}
      {data && !data.rules.length && (
        <p>{tr('Pilot continues to monitor the services.')}</p>
      )}
      {data?.rules.map((r) => (
        <div key={r.id} className="plan-row">
          <div>
            <strong>
              {r.name || tr('Service #') + r.service_id} ·{' '}
              {r.eligible && data.targets.some((t) => matches(r, t))
                ? tr('Active [feminine]')
                : tr('Destination not available')}
            </strong>
            <p>
              {tr('Host #')}
              {r.host_id} · {r.container.slice(0, 12)} · {r.failures}{' '}
              {tr('errors · minimum wait')} {r.cooldown} min ·{' '}
              {serverText(r.channel)}
            </p>
          </div>
          <Button
            disabled={busy}
            onClick={() => save({ action: 'pause', id: r.id })}
          >
            {tr('Suspend')}
          </Button>
        </div>
      ))}
      {data?.runs.map((run) => (
        <Incident key={run.operation_id} run={run} />
      ))}
      {open && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!busy) setOpen(v)
          }}
        >
          <DialogContent>
            <DialogTitle>{tr('Authorizes automatic reboot')}</DialogTitle>
            <DialogDescription>
              {tr(
                'Pilot can restart only one container by accident if HTTP controls fail due to connection problems or 5xx errors. After reboot awaits two successful controls and records the outcome in notifications.',
              )}
            </DialogDescription>
            {!chosen ? (
              <>
                <p>
                  {tr(
                    'No new destination available. Associates the service to a local container running and verify that it is out of maintenance.',
                  )}
                </p>
                <p>
                  {tr('The server must authorize the URL in')}{' '}
                  <code>PILOT_MONITOR_URLS</code>{' '}
                  {tr('and the full host/ID pair of the container in')}{' '}
                  <code>PILOT_AUTONOMOUS_TARGETS</code>.
                </p>
                <Button onClick={() => setOpen(false)}>{tr('Close')}</Button>
              </>
            ) : (
              <form className="plan" noValidate onSubmit={submit}>
                <FormField label={tr('Service')}>
                  <Picker
                    value={selection}
                    onValueChange={select}
                    options={targets.map((t) => [
                      String(t.service_id),
                      t.name + (' ' + tr('· host #')) + t.host_id,
                    ])}
                  />
                </FormField>
                <code>{chosen.container}</code>
                <FormField label={tr('Consecutive errors (3–10)')}>
                  <Input name="failures" inputMode="numeric" defaultValue="3" />
                </FormField>
                <FormField label={tr('Minimum interval in minutes (15–1440)')}>
                  <Input
                    name="cooldown"
                    inputMode="numeric"
                    defaultValue="60"
                  />
                </FormField>
                <FormField label={tr('Channel for the outcome')}>
                  <Picker
                    name="channel"
                    options={['Pannello', 'Telegram', 'Gotify', 'Webhook'].map(
                      (c) => [c, serverText(c)],
                    )}
                  />
                </FormField>
                <p>
                  {tr(
                    'The reboot stops connections and is not reversible. You can suspend the rule until you send the command.',
                  )}
                </p>
                {error && <Alert>{error}</Alert>}
                <div className="plan-row">
                  <Button
                    type="button"
                    disabled={busy}
                    onClick={() => setOpen(false)}
                  >
                    {tr('Cancel')}
                  </Button>
                  <Button disabled={busy} type="submit">
                    {tr('Authorize restart')}
                  </Button>
                </div>
              </form>
            )}
          </DialogContent>
        </Dialog>
      )}
    </section>
  )
}
