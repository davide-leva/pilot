import { Picker } from './Picker'
import React, { useEffect, useState } from 'react'
import { Button, Badge, Alert } from '@avel/ui'
import { Download, RefreshCw, Pause, Play, Search } from 'lucide-react'
import {
  list,
  containers,
  demo,
  containerAction,
  agents,
  logStream,
} from './api'
import {
  inventory,
  demoLog,
  matchesLog,
  readLogs,
  logSources,
  mergeLogs,
} from './fleet'
import { Confirm } from './Overview'
import './fleet.css'

function Select({ label, value, change, options }) {
  return (
    <Picker
      aria-label={label}
      value={value}
      onValueChange={change}
      options={[['', label], ...options]}
    />
  )
}
function SearchBox({ value, change, label }) {
  return (
    <div className="search">
      <Search />
      <input
        type="search"
        className="avel-input"
        placeholder={label}
        aria-label={label}
        value={value}
        onChange={(e) => change(e.target.value)}
      />
    </div>
  )
}
function Hosts({ rows, value, change }) {
  return (
    <Select
      label="Tutti gli host"
      value={value}
      change={change}
      options={[...new Map(rows.map((r) => [r.host.id, r.host.name]))]}
    />
  )
}
export function Fleet({ page, logKey }) {
  const logs = page === 'logs'
  const [version, reload] = useState(0),
    [snapshot, set] = useState(null)
  useEffect(() => {
    let active = true
    const errors = []
    async function load() {
      const [hosts, services, nodes] = await Promise.all([
        list('docker'),
        logs && demo
          ? list('services').catch((e) => {
              errors.push('Servizi · ' + e.message)
              return []
            })
          : [],
        logs && !demo ? agents() : [],
      ])
      await Promise.all(
        hosts.map(async (host) => {
          try {
            host.containers = await containers(host)
          } catch (e) {
            errors.push(host.name + ' · ' + e.message)
            host.containers = []
          }
        }),
      )
      if (active)
        set({
          rows:
            logs && !demo
              ? logSources(nodes, hosts)
              : inventory(hosts, services),
          errors,
        })
    }
    load().catch((e) => {
      if (active) set({ errors: [e.message] })
    })
    return () => {
      active = false
    }
  }, [version, logs])
  function refresh() {
    if (!logs || demo) set(null)
    reload((v) => v + 1)
  }
  return (
    <>
      <div className="heading">
        <div>
          <h1>{logs ? 'Log centralizzati' : 'Aggiornamenti Docker'}</h1>
          <p>
            {logs
              ? demo
                ? 'Consulta i messaggi di container e servizi su tutti gli host.'
                : 'Consulta il journal degli host e i log dei container Docker.'
              : 'Confronta le versioni delle immagini e scegli quali container aggiornare.'}
          </p>
        </div>
        <Button variant="secondary" disabled={!snapshot} onClick={refresh}>
          <RefreshCw className={!snapshot ? 'spin' : ''} />
          {logs ? 'Riconnetti' : 'Verifica di nuovo'}
        </Button>
      </div>
      {snapshot?.errors.map((e, i) => (
        <Alert key={i} tone="danger">
          {e}
        </Alert>
      ))}
      {!snapshot ? (
        <p>Caricamento…</p>
      ) : (
        snapshot.rows &&
        (logs ? (
          <Logs rows={snapshot.rows} logKey={logKey} />
        ) : (
          <Updates rows={snapshot.rows} />
        ))
      )}
    </>
  )
}
function Updates({ rows }) {
  const [host, setHost] = useState(''),
    [query, search] = useState(''),
    [selected, select] = useState([]),
    [pending, confirm] = useState([]),
    [results, report] = useState({}),
    [progress, setProgress] = useState('')
  const available = rows.filter((r) => r.c.image_update?.available)
  const visible = available.filter(
    (r) =>
      (!host || String(r.host.id) === host) &&
      [r.name, r.c.image, r.host.name]
        .join(' ')
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  )
  const eligible = visible.filter((r) => r.eligible && !results[r.key]?.ok)
  const chosen = eligible.filter((r) => selected.includes(r.key))
  const all = chosen.length > 0 && chosen.length === eligible.length
  async function run() {
    for (const r of pending) {
      setProgress(r.host.name + ' · ' + r.name)
      let result
      try {
        await containerAction(r.host, r.c, 'update')
        result = { ok: true, text: demo ? 'Aggiornato' : 'In coda' }
      } catch (e) {
        result = { ok: false, text: e.message }
      }
      report((prev) => ({ ...prev, [r.key]: result }))
    }
    setProgress('')
    select([])
  }
  return (
    <section className="panel fleet">
      <div className="fleet-tools">
        <SearchBox
          label="Cerca container o immagine"
          value={query}
          change={(v) => {
            search(v)
            select([])
          }}
        />
        <Hosts
          rows={rows}
          value={host}
          change={(v) => {
            setHost(v)
            select([])
          }}
        />
        <Button disabled={!chosen.length} onClick={() => confirm(chosen)}>
          <Download />
          Aggiorna selezione ({chosen.length})
        </Button>
      </div>
      {visible.length ? (
        <div className="scroll">
          <table>
            <thead>
              <tr>
                <th>
                  <input
                    type="checkbox"
                    aria-label="Seleziona tutti gli aggiornamenti"
                    checked={all}
                    disabled={!eligible.length}
                    onChange={() =>
                      select(all ? [] : eligible.map((r) => r.key))
                    }
                  />
                  Container
                </th>
                <th>Host</th>
                <th>Installata</th>
                <th>Disponibile</th>
                <th>Azione</th>
              </tr>
            </thead>
            <tbody>
              {visible.map((r) => {
                const { c, key } = r,
                  u = c.image_update,
                  res = results[key],
                  done = res?.ok && demo
                const current =
                  u.current_version || c.image?.match(/:([^/:@]+)$/)?.[1] || '—'
                return (
                  <tr key={key}>
                    <td>
                      <input
                        type="checkbox"
                        aria-label={
                          'Seleziona ' + r.name + ' su ' + r.host.name
                        }
                        checked={selected.includes(key)}
                        disabled={!r.eligible || res?.ok}
                        onChange={(e) =>
                          select(
                            e.target.checked
                              ? [...selected, key]
                              : selected.filter((k) => k !== key),
                          )
                        }
                      />
                      <a
                        className="host-link"
                        href={'#/docker/container/' + r.host.id + '/' + c.id}
                      >
                        {r.name}
                      </a>
                      <small>{c.image?.replace(/:[^/:]+$/, '')}</small>
                    </td>
                    <td data-label="Host">{r.host.name}</td>
                    <td data-label="Installata">
                      {done ? u.latest_version : current}
                    </td>
                    <td data-label="Disponibile">
                      {done ? '—' : u.latest_version || 'Nuova immagine'}
                    </td>
                    <td>
                      {res?.ok ? (
                        <Badge tone="success">{res.text}</Badge>
                      ) : !r.eligible ? (
                        <Badge tone="warning">
                          {u.stale
                            ? 'Dati obsoleti'
                            : r.host.stats?.reachable === false
                              ? 'Host offline'
                              : 'Container non attivo'}
                        </Badge>
                      ) : (
                        <>
                          {res && <div role="alert">{res.text}</div>}
                          <Button
                            variant="secondary"
                            onClick={() => confirm([r])}
                          >
                            {res ? 'Riprova' : 'Aggiorna'}
                          </Button>
                        </>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      ) : (
        <p>
          {available.length
            ? 'Nessun risultato per i filtri selezionati.'
            : 'Nessun aggiornamento segnalato dagli host disponibili.'}
        </p>
      )}
      {pending.length > 0 && (
        <Confirm
          title="Aggiornare le immagini?"
          description="I container selezionati potrebbero riavviarsi e interrompere temporaneamente i servizi."
          action="Conferma aggiornamento"
          close={() => confirm([])}
          run={run}
        >
          {pending.map((r) => (
            <p key={r.key}>
              {r.host.name} · {r.name} →{' '}
              {r.c.image_update.latest_version || 'Nuova immagine'}
            </p>
          ))}
          {progress && <p role="status">Aggiornamento di {progress}…</p>}
        </Confirm>
      )}
    </section>
  )
}

const empty = { host: '', container: '', service: '', level: '', query: '' }
function Logs({ rows, logKey }) {
  const [filters, set] = useState(() =>
      logKey
        ? { ...empty, container: logKey, host: logKey.split(':')[0] }
        : empty,
    ),
    [entries, write] = useState([]),
    [paused, pause] = useState(null),
    [error, fail] = useState(''),
    [connected, connect] = useState(false),
    [archive, enableArchive] = useState(false),
    [tail, setTail] = useState(100),
    [warning, warn] = useState('')
  const service = demo ? '' : filters.service
  const [node, source] = demo
    ? []
    : filters.container
      ? filters.container.split(':')
      : [filters.host]
  useEffect(() => {
    const controller = new AbortController()
    const append = (batch) => write((old) => mergeLogs(old, batch))
    if (demo) {
      const running = rows.filter((r) => r.c.state === 'running')
      if (!running.length) return
      const now = Date.now()
      let i = 100
      append(
        Array.from({ length: i }, (_, j) =>
          demoLog(running, j, now - (i - j) * 2000),
        ),
      )
      connect(true)
      const timer = setInterval(
        () => append([demoLog(running, i++, Date.now())]),
        2000,
      )
      return () => clearInterval(timer)
    }
    if (!rows.length) return
    if (source && !rows.some((r) => r.key === node + ':' + source)) {
      write([])
      fail(
        'Sorgente assente dall’inventario. Azzera i filtri o aggiorna la connessione.',
      )
      connect(false)
      return
    }
    let retry,
      delay = 1000
    write([])
    connect(false)
    warn('')
    fail('')
    async function start() {
      try {
        const stream = await logStream(
          controller.signal,
          node,
          source,
          tail,
          service,
        )
        if (controller.signal.aborted) return
        enableArchive(stream.archive)
        connect(true)
        fail('')
        warn('')
        await readLogs(
          stream.body,
          rows,
          (batch) => {
            delay = 1000
            if (!controller.signal.aborted) append(batch)
          },
          (event, row) => {
            if (event.expired) window.dispatchEvent(new Event('expired'))
            if (event.warning)
              warn(
                (row ? row.host.name + ' · ' + row.name + ' · ' : '') +
                  event.warning,
              )
          },
        )
      } catch {
        if (controller.signal.aborted) return
      }
      if (controller.signal.aborted) return
      connect(false)
      fail(
        'Connessione interrotta o agent non disponibile. Riconnessione automatica…',
      )
      retry = setTimeout(start, delay)
      delay = Math.min(delay * 2, 15000)
    }
    start()
    return () => {
      controller.abort()
      clearTimeout(retry)
    }
  }, [rows, node, source, tail, service])
  const scoped = rows.filter(
    (r) => !filters.host || String(r.host.id) === filters.host,
  )
  const visible = (paused || entries).filter((r) => matchesLog(r, filters))
  const change = (key) => (value) =>
    set({
      ...filters,
      [key]: value,
      ...(key === 'host'
        ? { service: '', container: '' }
        : key === 'service'
          ? { container: '' }
          : {}),
    })
  return (
    <section className="panel fleet">
      <div className="fleet-tools">
        <SearchBox
          label="Cerca nei log"
          value={filters.query}
          change={change('query')}
        />
        <Badge tone={paused || !connected ? 'neutral' : 'success'}>
          {paused
            ? 'In pausa'
            : connected
              ? 'In diretta'
              : error
                ? 'Disconnesso'
                : 'In attesa'}
        </Badge>
        <Button
          variant="secondary"
          disabled={!connected && !paused}
          onClick={() => pause(paused ? null : entries)}
        >
          {paused ? <Play /> : <Pause />}
          {paused ? 'Riprendi' : 'Pausa'}
        </Button>
      </div>
      <div className="fleet-tools log-filters">
        <Hosts rows={rows} value={filters.host} change={change('host')} />
        <Select
          label={demo ? 'Tutti i servizi' : 'Servizi Compose'}
          options={[...new Set(scoped.flatMap((r) => r.services))]
            .sort()
            .map((s) => [s, s])}
          value={filters.service}
          change={change('service')}
        />
        <Select
          label={demo ? 'Tutti i container' : 'Tutte le sorgenti'}
          options={scoped
            .filter(
              (r) => !filters.service || r.services.includes(filters.service),
            )
            .map((r) => [r.key, r.name + ' · ' + r.host.name])}
          value={filters.container}
          change={change('container')}
        />
        <Select
          label="Tutti i livelli"
          options={['debug', 'info', 'warn', 'error', 'fatal'].map((l) => [
            l,
            l.toUpperCase(),
          ])}
          value={filters.level}
          change={change('level')}
        />
        <Button variant="ghost" onClick={() => set(empty)}>
          Azzera filtri
        </Button>
      </div>
      {warning && <Alert tone="warning">{warning}</Alert>}
      {error && <Alert tone="danger">{error}</Alert>}
      {!demo && !rows.length && <p>Nessun agent registrato.</p>}
      <div className="log-meta">
        {visible.length} messaggi · Più recenti in alto
        {demo ? ' · Dati simulati' : ''}
        {archive && (
          <Button
            variant="ghost"
            onClick={() => setTail(tail === 100 ? 500 : 100)}
          >
            {tail === 100 ? 'Storico 24 ore · fino a 500' : 'Ultimi 100'}
          </Button>
        )}
      </div>
      <div className="log-list">
        {visible.map((r, i) => (
          <div
            className="log-entry"
            key={r.key + ':' + (r.id || r.time + ':' + i)}
          >
            <time title={new Date(r.time).toLocaleString('it')}>
              {new Date(r.time).toLocaleTimeString('it')}
            </time>
            <b data-level={r.level}>{r.level.toUpperCase()}</b>
            <span>{r.host.name}</span>
            <a
              className="host-link"
              href={
                r.c
                  ? '#/docker/container/' + (r.env ?? r.host.id) + '/' + r.c.id
                  : '#/network/host/' + r.host.id
              }
            >
              {r.name}
            </a>
            <code>{r.message}</code>
          </div>
        ))}
        {!visible.length && (
          <p>
            {entries.length
              ? 'Nessun messaggio corrisponde ai filtri.'
              : 'Nessun messaggio disponibile.'}
          </p>
        )}
      </div>
    </section>
  )
}
