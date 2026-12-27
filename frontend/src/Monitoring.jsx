import { serverText, tr, locale } from './i18n.js'
import { Recovery } from './Recovery'
import React, { useEffect, useState } from 'react'
import {
  Button,
  Badge,
  Alert,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  FormField,
  Input,
} from '@avel/ui'
import { RefreshCw } from 'lucide-react'
import { monitorSnapshot, monitorChange } from './api'
import { serviceState } from './operations'
import { percent } from './dockerData'
import { Tabs } from './NetworkTools'
import { availability, day } from './monitor'
import { Rules } from './Rules'
const date = (t) => new Date(t).toLocaleString(locale)
function Status({ s }) {
  const [label, tone] = serviceState(s)
  return <Badge tone={tone}>{label}</Badge>
}
function Services({ services, history, now }) {
  const [days, range] = useState(1),
    [query, search] = useState('')
  const from = now - days * day
  return (
    <section className="panel p-card">
      <div className="p-row">
        <input
          className="avel-input p-select"
          placeholder={tr('Search for service')}
          value={query}
          onChange={(e) => search(e.target.value)}
        />
        <Tabs
          items={{
            1: tr('24 hours'),
            7: tr('7 days'),
            30: tr('30 days'),
          }}
          value={String(days)}
          select={(v) => range(+v)}
        />
      </div>
      <p>
        {tr(
          'Availability on the observed samples · Green online, orange breaks, gray without data.',
        )}{' '}
        {tr(
          'The server excludes maintenance and data missing from the calculation.',
        )}
      </p>
      {!services.length && (
        <p>
          {tr('No service in the catalog.')}{' '}
          <a className="host-link" href="#/services">
            {tr('Open services')}
          </a>
        </p>
      )}
      {services
        .filter((s) =>
          (s.name + ' ' + s.domain).toLowerCase().includes(query.toLowerCase()),
        )
        .map((s) => {
          const items = history[s.id] || [],
            value = availability(items, from, now + 1)
          return (
            <div className="p-row service-sample" key={s.id}>
              <a className="host-link" href={'#/services/' + s.id}>
                {s.name}
                <small>
                  {s.tls ? 'HTTPS' : 'HTTP'} ·{' '}
                  {s.status?.response_ms != null
                    ? s.status.response_ms + ' ms'
                    : '—'}
                </small>
              </a>
              <div className="p-bars">
                {Array.from(
                  {
                    length: 48,
                  },
                  (_, i) => {
                    const t = from + (i * days * day) / 48,
                      v = availability(
                        items,
                        t,
                        t + (days * day) / 48 + (i === 47 ? 1 : 0),
                      )
                    return (
                      <i
                        key={i}
                        title={date(t) + ' · ' + percent(v)}
                        className={
                          v == null ? '' : v < 99.99999 ? 'loss' : 'good'
                        }
                      />
                    )
                  },
                )}
              </div>
              <b>
                {value == null
                  ? '—'
                  : value.toLocaleString(locale, {
                      maximumFractionDigits: 3,
                    }) + '%'}
              </b>
              <div>
                <Status s={s} />
                {!s.maintenance && s.status?.message && (
                  <small>{serverText(s.status.message)}</small>
                )}
                {s.maintenance_manual && (
                  <small>
                    {tr('Up to')} {date(s.maintenance_until)}
                  </small>
                )}
                {s.maintenance_auto && (
                  <small>{maintenanceReasons[s.maintenance_auto]}</small>
                )}
                {s.maintenance_page === 'error' && (
                  <small>{tr('Check the NPM Proxy')}</small>
                )}
              </div>
            </div>
          )
        })}
    </section>
  )
}
const delivery = {
  panel: tr('Panel'),
  queued: tr('Notification in queue'),
  sending: tr('Send in progress'),
  sent: tr('Notification sent'),
  failed: tr('Send failed'),
  uncertain: tr('Uncertainty outcome'),
}
export const maintenanceReasons = {
  'docker.restart': tr('Reboot Docker'),
  'docker.update': tr('Docker Update'),
  'docker.stop': tr('Stop Docker'),
  deploy: 'Deploy',
  rollback: tr('Restore of the release'),
}
export function MaintenanceDialog({ service, apply, close }) {
  const [minutes, setMinutes] = useState('30')
  const [countdown, setCountdown] = useState(
    String(service.maintenance_countdown ?? 10),
  )
  const [busy, wait] = useState(false)
  const [error, fail] = useState('')
  const ending = service.maintenance_manual ?? service.maintenance
  const live = !ending && service.maintenance_managed
  async function submit(event) {
    event.preventDefault()
    if (busy) return
    if (
      !ending &&
      (!/^\d+$/.test(minutes) || +minutes < 1 || +minutes > 10080)
    ) {
      fail(tr('Enter a full number from 1 to 10080 minutes.'))
      return
    }
    if (live && (!/^\d+$/.test(countdown) || Number(countdown) > 120)) {
      fail(tr('Insert a countdown from 0 to 120 seconds.'))
      return
    }
    wait(true)
    try {
      await apply({
        service_id: service.id,
        ...(live
          ? {
              maintenance_countdown: Number(countdown),
            }
          : {}),
        minutes: ending ? 0 : Number(minutes),
      })
      close()
    } catch (e) {
      fail(e.message)
      wait(false)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close()
      }}
    >
      <DialogContent>
        <DialogTitle>
          {ending ? tr('End maintenance') : tr('Start maintenance')}
        </DialogTitle>
        <DialogDescription>
          {ending && service.maintenance_auto
            ? tr(
                'Automatic maintenance will continue until the end of the operation.',
              )
            : ending
              ? tr('Pilot will take over the controls on') +
                ' ' +
                service.name +
                tr(
                  '. Threshold timers will restart with the first valid sample.',
                )
              : tr('Pilot will suspend controls and alerts for') +
                ' ' +
                service.name +
                tr(
                  '. This interval will be excluded from availability calculations.',
                )}
        </DialogDescription>
        {!ending &&
          (service.maintenance_managed ? (
            <p>
              {tr('Proxy will show a')}{' '}
              <a
                className="host-link"
                href="/api/maintenance/preview"
                target="_blank"
                rel="noreferrer"
              >
                {tr('maintenance page')}
              </a>{' '}
              {tr('on the service domain.')}
            </p>
          ) : (
            <Alert tone="warning">
              {tr(
                'No proxy operated by Pilot. Maintenance will only concern monitoring.',
              )}
            </Alert>
          ))}
        <form noValidate onSubmit={submit}>
          {!ending && (
            <>
              <FormField label={tr('Duration in minutes')}>
                <Input
                  autoFocus
                  required
                  inputMode="numeric"
                  name="minutes"
                  value={minutes}
                  onValueChange={(value) => {
                    setMinutes(value)
                    fail('')
                  }}
                  aria-invalid={!!error}
                />
              </FormField>
              <div
                className="maintenance-times"
                role="group"
                aria-label={tr('Fast durations')}
              >
                {[
                  [15, '15 min'],
                  [30, '30 min'],
                  [60, tr('1 hour')],
                  [240, tr('4 hours')],
                  [1440, tr('1 day')],
                ].map(([value, label]) => (
                  <button
                    type="button"
                    key={value}
                    aria-pressed={minutes === String(value)}
                    onClick={() => {
                      setMinutes(String(value))
                      fail('')
                    }}
                  >
                    {label}
                  </button>
                ))}
              </div>
              <small>
                {tr(
                  'From 1 minute to 7 days. You can finish maintenance in advance.',
                )}
              </small>
              {live && (
                <>
                  <FormField label={tr('Countdown in seconds')}>
                    <Input
                      name="countdown"
                      inputMode="numeric"
                      value={countdown}
                      onValueChange={(value) => {
                        setCountdown(value)
                        fail('')
                      }}
                    />
                  </FormField>
                  <small>
                    {tr(
                      'From 0 to 120 seconds, even for automatic interventions. Proxy immediately comes into maintenance. Open tabs show warning before charging.',
                    )}
                  </small>
                </>
              )}
            </>
          )}
          {error && <Alert tone="danger">{error}</Alert>}
          <footer>
            <Button
              type="button"
              variant="secondary"
              disabled={busy}
              onClick={close}
            >
              {tr('Cancel')}
            </Button>
            <Button type="submit" disabled={busy}>
              {busy
                ? tr('Saving…')
                : ending
                  ? tr('End maintenance')
                  : tr('Start maintenance')}
            </Button>
          </footer>
        </form>
      </DialogContent>
    </Dialog>
  )
}
export function Monitoring({ section }) {
  const [snapshot, set] = useState(null),
    [error, fail] = useState(''),
    [tab, choose] = useState(section === 'events' ? 'events' : 'services'),
    [version, reload] = useState(0),
    [busy, wait] = useState(false)
  const refresh = () => reload((v) => v + 1)
  useEffect(() => {
    let active = true,
      timer
    async function read() {
      try {
        const next = await monitorSnapshot()
        if (active) {
          set((current) =>
            current && current.revision > next.revision ? current : next,
          )
          fail('')
        }
      } catch (e) {
        if (active) fail(e.message)
      }
      if (active) timer = setTimeout(read, 10000)
    }
    read()
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [version])
  async function saveRules(rules) {
    if (busy) throw Error(tr('Saving'))
    wait(true)
    try {
      const res = await monitorChange({
        revision: snapshot.revision,
        rules,
      })
      set((s) => ({
        ...s,
        revision: res.revision,
        rules,
      }))
      refresh()
    } finally {
      wait(false)
    }
  }
  const resources = {
    host: [],
    container: [],
    service: [],
    cert: [],
    ...snapshot?.resources,
  }
  const active = Object.values(snapshot?.states || {})
    .flatMap((r) => Object.values(r))
    .filter((s) => s.active).length
  return (
    <>
      <div className="heading">
        <div>
          <h1>{tr('Monitoring')}</h1>
          <p>
            {snapshot?.sampled_at
              ? tr('Last sample ·') + ' ' + date(snapshot.sampled_at)
              : tr('Waiting for the first sample')}{' '}
            · {active} {tr('alarms open')}
          </p>
        </div>
        <Button variant="secondary" disabled={busy} onClick={refresh}>
          <RefreshCw />
          {tr('Refresh')}
        </Button>
      </div>
      {error && <Alert tone="danger">{error}</Alert>}
      {snapshot && (
        <>
          {!snapshot.resources.service && (
            <Alert tone="warning">
              {tr('Open alarms await new readings.')}
            </Alert>
          )}
          <Tabs
            value={tab}
            select={choose}
            items={{
              services: tr('Services'),
              hosts: tr('Host and traffic'),
              rules: tr('Rules'),
              events: tr('Notifications'),
              recovery: tr('Recovery'),
            }}
          />
          {tab === 'services' && (
            <Services
              services={snapshot.services}
              history={snapshot.history}
              now={Date.now()}
            />
          )}
          {tab === 'hosts' && (
            <section className="panel p-card">
              <h2>{tr('Host and traffic by interface')}</h2>
              <p>
                {tr(
                  'Open a host to choose the interface and consult the last two hours.',
                )}
              </p>
              {!resources.host.length && <p>{tr('No hosts available.')}</p>}
              {resources.host.map((h) => (
                <a
                  key={h.id}
                  className="summary-line host-link"
                  href={'#/network/host/' + h.id}
                >
                  {h.name} · {h.online === 'up' ? 'Online' : 'Offline'} · CPU{' '}
                  {percent(h.cpu)} {tr('· Memory')} {percent(h.memory)}{' '}
                  {tr('· Disk')} {percent(h.disk)}
                </a>
              ))}
            </section>
          )}
          {tab === 'recovery' && <Recovery />}
          {tab === 'rules' && (
            <Rules
              telegram={snapshot.telegram}
              gotify={snapshot.gotify}
              webhook={snapshot.webhook}
              states={snapshot.states}
              resources={resources}
              rules={snapshot.rules}
              save={saveRules}
            />
          )}
          {tab === 'events' && (
            <section className="panel p-card">
              <h2>{tr('Notifications and activities')}</h2>
              {!snapshot.events.length && (
                <p>
                  {tr('There are no events yet.')}{' '}
                  <button className="host-link" onClick={() => choose('rules')}>
                    {tr('Set up a rule')}
                  </button>
                </p>
              )}
              {snapshot.events.map((e) => (
                <div className="p-row" key={e.id}>
                  <div>
                    <strong>{e.message}</strong>
                    <p>
                      {date(e.occurred_at)} ·{' '}
                      {e.channel && e.channel !== 'Pannello'
                        ? e.channel + ' · '
                        : ''}
                      {delivery[e.delivery]}
                    </p>
                  </div>
                  <Badge
                    tone={
                      e.kind === 'alert'
                        ? 'danger'
                        : e.kind === 'recovery'
                          ? 'success'
                          : 'neutral'
                    }
                  >
                    {e.kind === 'alert'
                      ? tr('Alert ·') + ' ' + serverText(e.severity)
                      : e.kind === 'recovery'
                        ? tr('Return')
                        : tr('Configuration')}
                  </Badge>
                </div>
              ))}
            </section>
          )}
        </>
      )}
    </>
  )
}
