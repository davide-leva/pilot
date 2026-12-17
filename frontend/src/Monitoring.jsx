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
import { list, demo, containers, monitorSnapshot, monitorChange } from './api'
import { serviceState } from './operations'
import { percent } from './dockerData'
import { Tabs } from './NetworkTools'
import { observe, availability, demoSeries, day } from './monitor'
import { loadRules, sources, matches } from './rules'
import { Rules } from './Rules'
const prefix = demo ? 'pilot.demo.monitor.' : 'pilot.monitor.'
const date = (t) => new Date(t).toLocaleString('it')
function Status({ s }) {
  const [label, tone] = serviceState(s)
  return <Badge tone={tone}>{label}</Badge>
}
function Services({ services, history, now, maintain }) {
  const [days, range] = useState(1),
    [query, search] = useState('')
  const from = now - days * day
  return (
    <section className="panel p-card">
      <div className="p-row">
        <input
          className="avel-input p-select"
          placeholder="Cerca servizio"
          value={query}
          onChange={(e) => search(e.target.value)}
        />
        <Tabs
          items={{ 1: '24 ore', 7: '7 giorni', 30: '30 giorni' }}
          value={String(days)}
          select={(v) => range(+v)}
        />
      </div>
      <p>
        Disponibilità sui campioni osservati · Verde online, arancio
        interruzioni, grigio senza dati.{' '}
        {demo
          ? 'Storico e latenze simulati.'
          : 'Il server esclude manutenzione e dati mancanti dal calcolo.'}
      </p>
      {!services.length && (
        <p>
          Nessun servizio nel catalogo.{' '}
          <a className="host-link" href="#/services">
            Apri servizi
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
                    : demo && s.status?.code === 'up'
                      ? 18 + Number(s.id) * 7 + ' ms'
                      : '—'}
                </small>
              </a>
              <div className="p-bars">
                {Array.from({ length: 48 }, (_, i) => {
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
                })}
              </div>
              <b>
                {value == null
                  ? '—'
                  : value.toLocaleString('it', { maximumFractionDigits: 3 }) +
                    '%'}
              </b>
              <div>
                <Status s={s} />
                {maintain && (
                  <div>
                    {s.maintenance && (
                      <small>Fino al {date(s.maintenance_until)}</small>
                    )}
                    <button className="host-link" onClick={() => maintain(s)}>
                      {s.maintenance ? 'Termina' : 'Manutenzione'}
                    </button>
                  </div>
                )}
              </div>
            </div>
          )
        })}
    </section>
  )
}

export function Monitoring() {
  return demo ? <DemoMonitoring /> : <ServerMonitoring />
}
function DemoMonitoring() {
  const [tab, choose] = useState('services'),
    [rules, setRules] = useState(() =>
      loadRules(JSON.parse(localStorage.getItem(prefix + 'rules'))),
    ),
    [snapshot, set] = useState(null),
    [version, reload] = useState(0),
    [busy, load] = useState(true),
    [live, toggle] = useState(true)
  function save(next) {
    localStorage.setItem(prefix + 'rules', JSON.stringify(next))
    setRules(next)
  }
  useEffect(() => {
    let active = true,
      timer
    async function read() {
      load(true)
      const data = {},
        errors = []
      await Promise.all(
        ['services', 'docker', 'certs'].map(async (k) => {
          try {
            data[k] = await list(k)
          } catch (e) {
            errors.push(k + ' · ' + e.message)
          }
        }),
      )
      await Promise.all(
        (data.docker || []).map(async (h) => {
          try {
            h.containers = await containers(h)
          } catch (e) {
            errors.push(h.name + ' · ' + e.message)
          }
        }),
      )
      if (!active) return
      const now = Date.now(),
        key = prefix + 'samples'
      const prev = JSON.parse(localStorage.getItem(key) || '{}')
      const offline = now - prev.lastRead < 90000 ? { ...prev.offline } : {}
      for (const h of data.docker || [])
        if (h.stats?.reachable === false) offline[h.id] ??= now
        else delete offline[h.id]
      const history = observe(prev.history || {}, data.services || [], now)

      const record = { lastRead: now, offline, history }
      try {
        localStorage.setItem(key, JSON.stringify(record))
      } catch {
        errors.push('Spazio locale insufficiente per lo storico.')
      }
      if (demo)
        for (const s of data.services || [])
          history[s.id] = [
            ...demoSeries(s, history[s.id][0].start),
            ...history[s.id],
          ]
      set({ data, now, errors, ...record })
      load(false)
      if (live) timer = setTimeout(read, 30000)
    }
    read()
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [version, live])
  if (!snapshot) return <p>Caricamento monitoraggio…</p>

  const { data, now, history, offline, errors } = snapshot
  const services = data.services || [],
    resources = sources(data, now, offline)
  const count = rules.filter(
    (r) => r.enabled && matches(r, resources).length,
  ).length
  return (
    <>
      <div className="heading">
        <div>
          <h1>Monitoraggio</h1>
          <p>Ultima lettura · {date(now)}</p>
        </div>
        <div className="actions">
          <label>
            <input
              type="checkbox"
              checked={live}
              onChange={(e) => toggle(e.target.checked)}
            />{' '}
            Ogni 30 s
          </label>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => reload((v) => v + 1)}
          >
            <RefreshCw className={busy ? 'spin' : ''} />
            Aggiorna
          </Button>
        </div>
      </div>
      {errors.map((e, i) => (
        <Alert key={i} tone="warning">
          {e}
        </Alert>
      ))}

      <Tabs
        value={tab}
        select={choose}
        items={{ services: 'Servizi', rules: 'Notifiche' }}
      />
      {tab === 'services' ? (
        <>
          {count > 0 && (
            <button className="notice-link" onClick={() => choose('rules')}>
              <span />
              {count === 1 ? '1 regola attivata' : count + ' regole attivate'} ·
              Vedi notifiche →
            </button>
          )}
          <Services {...{ services, history, now }} />
        </>
      ) : (
        <Rules {...{ resources, rules, save }} />
      )}
    </>
  )
}

const delivery = {
  panel: 'Pannello',
  queued: 'Notifica in coda',
  sending: 'Invio in corso',
  sent: 'Notifica inviata',
  failed: 'Invio fallito',
  uncertain: 'Esito incerto',
}
function MaintenanceDialog({ service, apply, close }) {
  const [minutes, setMinutes] = useState('30')
  const [busy, wait] = useState(false)
  const [error, fail] = useState('')
  const ending = service.maintenance
  async function submit(event) {
    event.preventDefault()
    if (busy) return
    if (
      !ending &&
      (!/^\d+$/.test(minutes) || +minutes < 1 || +minutes > 10080)
    ) {
      fail('Inserisci un numero intero da 1 a 10080 minuti.')
      return
    }
    wait(true)
    try {
      await apply({
        service_id: service.id,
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
          {ending ? 'Termina manutenzione' : 'Avvia manutenzione'}
        </DialogTitle>
        <DialogDescription>
          {ending
            ? 'Pilot riprenderà subito i controlli su ' +
              service.name +
              '. La durata delle soglie ripartirà dal primo campione valido.'
            : 'Pilot sospenderà i controlli e gli avvisi per ' +
              service.name +
              '. Questo intervallo sarà escluso dal calcolo della disponibilità.'}
        </DialogDescription>
        <form noValidate onSubmit={submit}>
          {!ending && (
            <>
              <FormField label="Durata in minuti">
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
                aria-label="Durate rapide"
              >
                {[
                  [15, '15 min'],
                  [30, '30 min'],
                  [60, '1 ora'],
                  [240, '4 ore'],
                  [1440, '1 giorno'],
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
                Da 1 minuto a 7 giorni. Puoi terminare la manutenzione in
                anticipo.
              </small>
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
              Annulla
            </Button>
            <Button type="submit" disabled={busy}>
              {busy
                ? 'Salvataggio…'
                : ending
                  ? 'Riprendi controlli'
                  : 'Avvia manutenzione'}
            </Button>
          </footer>
        </form>
      </DialogContent>
    </Dialog>
  )
}
function ServerMonitoring() {
  const [snapshot, set] = useState(null),
    [error, fail] = useState(''),
    [tab, choose] = useState('services'),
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
  async function apply(data) {
    if (busy) throw Error('Salvataggio in corso')
    wait(true)
    try {
      const res = await monitorChange({ revision: snapshot.revision, ...data })
      set((s) => ({
        ...s,
        revision: res.revision,
        rules: data.rules || s.rules,
      }))
      refresh()
    } finally {
      wait(false)
    }
  }
  const [maintenance, maintain] = useState(null)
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
          <h1>Monitoraggio</h1>
          <p>
            {snapshot?.sampled_at
              ? 'Ultimo campione · ' + date(snapshot.sampled_at)
              : 'In attesa del primo campione'}{' '}
            · {active} allarmi aperti
          </p>
        </div>
        <Button variant="secondary" disabled={busy} onClick={refresh}>
          <RefreshCw />
          Aggiorna
        </Button>
      </div>
      {error && <Alert tone="danger">{error}</Alert>}
      {snapshot && (
        <>
          {!snapshot.resources.service && (
            <Alert tone="warning">
              Campionamento non aggiornato. Gli allarmi aperti attendono nuove
              letture.
            </Alert>
          )}
          <Tabs
            value={tab}
            select={choose}
            items={{
              services: 'Servizi',
              hosts: 'Host e traffico',
              rules: 'Regole',
              events: 'Notifiche',
            }}
          />
          {tab === 'services' && (
            <Services
              services={snapshot.services}
              history={snapshot.history}
              now={Date.now()}
              maintain={(service) =>
                maintain({ service, revision: snapshot.revision })
              }
            />
          )}
          {maintenance && (
            <MaintenanceDialog
              service={maintenance.service}
              apply={(data) =>
                apply({ ...data, revision: maintenance.revision })
              }
              close={() => maintain(null)}
            />
          )}
          {tab === 'hosts' && (
            <section className="panel p-card">
              <h2>Host e traffico per interfaccia</h2>
              <p>
                Apri un host per scegliere l’interfaccia e consultare le ultime
                due ore.
              </p>
              {!resources.host.length && <p>Nessun host disponibile.</p>}
              {resources.host.map((h) => (
                <a
                  key={h.id}
                  className="summary-line host-link"
                  href={'#/network/host/' + h.id}
                >
                  {h.name} · {h.online === 'up' ? 'Online' : 'Offline'} · CPU{' '}
                  {percent(h.cpu)} · Memoria {percent(h.memory)} · Disco{' '}
                  {percent(h.disk)}
                </a>
              ))}
            </section>
          )}
          {tab === 'rules' && (
            <Rules
              server
              telegram={snapshot.telegram}
              gotify={snapshot.gotify}
              webhook={snapshot.webhook}
              states={snapshot.states}
              resources={resources}
              rules={snapshot.rules}
              save={(rules) => apply({ rules })}
            />
          )}
          {tab === 'events' && (
            <section className="panel p-card">
              <h2>Notifiche e attività</h2>
              {!snapshot.events.length && (
                <p>
                  Non ci sono ancora eventi.{' '}
                  <button className="host-link" onClick={() => choose('rules')}>
                    Configura una regola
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
                      ? 'Allarme · ' + e.severity
                      : e.kind === 'recovery'
                        ? 'Rientro'
                        : 'Configurazione'}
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
