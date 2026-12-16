import React, { useEffect, useState } from 'react'
import { Button, Badge, Alert } from '@avel/ui'
import { RefreshCw } from 'lucide-react'
import { list, demo, containers } from './api'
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
function Services({ services, history, now }) {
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
          : 'Campionamento locale con Monitoraggio aperto.'}
      </p>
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
              <Status s={s} />
            </div>
          )
        })}
    </section>
  )
}

export function Monitoring() {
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
