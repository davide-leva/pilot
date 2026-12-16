import { Picker } from './Picker'
import React, { useEffect, useState, useRef } from 'react'
import { Button, Badge, Alert } from '@avel/ui'
import { Download, RefreshCw, Pause, Play, Search } from 'lucide-react'
import {
  list,
  containers,
  demo,
  containerAction,
  agents,
  logStream,
  scanImages,
  prepareDocker,
  decidePlan,
  operations,
} from './api'
import {
  inventory,
  demoLog,
  matchesLog,
  readLogs,
  logSources,
  mergeLogs,
  shortVersion,
  followUpdate,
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
    let active = true,
      timer
    const errors = []
    async function load() {
      const [hosts, services, nodes] = await Promise.all([
        list('docker'),
        logs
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
      const scanning = !logs && !demo && hosts.some((h) => h.scanning)
      if (active && !demo && !logs)
        timer = setTimeout(() => reload((v) => v + 1), scanning ? 2500 : 15000)
      if (active)
        set({
          scanning,
          rows:
            logs && !demo
              ? logSources(nodes, hosts, services)
              : inventory(hosts, services),
          errors,
        })
    }
    load().catch((e) => {
      if (active) set({ errors: [e.message] })
    })
    return () => {
      clearTimeout(timer)
      active = false
    }
  }, [version, logs])
  async function refresh() {
    if (!logs && !demo) {
      set(null)
      try {
        const result = await scanImages()
        if (!result.hosts)
          throw Error(
            'Nessun agent disponibile. Verifica la connessione e la versione dell’agent.',
          )
      } catch (e) {
        set({ ...snapshot, errors: [e.message] })
        return
      }
    }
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
        <Button
          variant="secondary"
          disabled={!snapshot || snapshot.scanning}
          onClick={refresh}
        >
          <RefreshCw className={!snapshot || snapshot.scanning ? 'spin' : ''} />
          {logs
            ? 'Riconnetti'
            : snapshot?.scanning
              ? 'Verifica in corso…'
              : 'Verifica di nuovo'}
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
          <Updates
            rows={snapshot.rows}
            scanning={snapshot.scanning}
            refreshRows={() => reload((v) => v + 1)}
          />
        ))
      )}
    </>
  )
}
function Updates({ rows, scanning, refreshRows }) {
  const [host, setHost] = useState(''),
    [query, search] = useState(''),
    [selected, select] = useState([]),
    [pending, confirm] = useState([]),
    [results, report] = useState({}),
    [progress, setProgress] = useState('')
  const started = useRef(false)
  const [preparing, prepare] = useState(false)
  const [problem, fail] = useState('')
  const available = demo
    ? rows.filter((r) => r.c.image_update?.available)
    : rows
  const visible = available.filter(
    (r) =>
      (!host || String(r.host.id) === host) &&
      [r.name, r.c.image, r.host.name]
        .join(' ')
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  )
  const eligible = visible.filter(
    (r) => !scanning && r.eligible && !results[r.key]?.ok,
  )
  const chosen = eligible.filter((r) => selected.includes(r.key))
  const all = chosen.length > 0 && chosen.length === eligible.length
  async function review(items) {
    if (demo) {
      confirm(items)
      return
    }
    started.current = false
    prepare(true)
    fail('')
    const plans = []
    try {
      for (const row of items) {
        const plan = await prepareDocker(row.host.hostNodeId, 'update', {
          container: row.c.id,
        })
        plans.push({ ...row, plan })
        if (plan.update?.digest !== row.c.image_update.latest_version)
          throw Error('Immagine cambiata. Ripeti la verifica.')
        if (
          plan.update.dependents?.some((d) =>
            items.some(
              (item) => item.host.id === row.host.id && item.c.id === d.id,
            ),
          )
        )
          throw Error(
            'Aggiorna separatamente il proprietario della rete e le immagini dei suoi dipendenti.',
          )
      }
      confirm(plans)
    } catch (e) {
      await Promise.allSettled(plans.map((r) => decidePlan(r.plan, true)))
      fail(e.message)
    } finally {
      prepare(false)
    }
  }
  async function run() {
    started.current = true
    for (const [i, r] of pending.entries()) {
      const status = (text) =>
        setProgress(r.host.name + ' · ' + r.name + ' · ' + text)
      status('Invio')
      let result
      try {
        if (demo) await containerAction(r.host, r.c, 'update')
        else await followUpdate(r.plan, decidePlan, operations, status)
        result = {
          digest: r.c.image_update.latest_version,
          ok: true,
          text: demo ? 'Aggiornato' : 'Verificato',
        }
      } catch (e) {
        result = { ok: false, text: e.message }
      }
      report((prev) => ({
        ...prev,
        [r.key]: result,
        [r.host.id + ':' + r.name]: result,
      }))
      if (!demo && !result.ok) {
        const rest = pending.slice(i + 1)
        await Promise.allSettled(
          rest.map((item) => decidePlan(item.plan, true)),
        )
        if (rest.length)
          fail(
            'Sequenza interrotta. I restanti aggiornamenti non sono stati avviati.',
          )
        break
      }
    }
    if (!demo) refreshRows()
    setProgress('')
    select([])
    confirm([])
  }
  return (
    <section className="panel fleet">
      {problem && <Alert tone="danger">{problem}</Alert>}
      {!demo && (
        <div className="log-meta">
          {scanning
            ? 'Confronto dei digest con i registri in corso…'
            : 'Usa “Verifica di nuovo” per controllare i tag. I risultati restano validi per 15 minuti.'}{' '}
          <a href="#/operations">Piani e job</a>
        </div>
      )}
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
        <Button
          disabled={preparing || !chosen.length}
          onClick={() => review(chosen)}
        >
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
                  u = c.image_update || {},
                  previous = results[r.host.id + ':' + r.name],
                  res =
                    results[key] ||
                    (previous?.ok &&
                    previous.digest === u.current_version &&
                    !u.available &&
                    !u.stale
                      ? previous
                      : null),
                  done = res?.ok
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
                        disabled={
                          scanning || preparing || !r.eligible || res?.ok
                        }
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
                      <span title={done ? u.latest_version : current}>
                        {shortVersion(done ? u.latest_version : current)}
                      </span>
                    </td>
                    <td data-label="Disponibile">
                      <span title={u.latest_version}>
                        {done
                          ? '—'
                          : shortVersion(u.latest_version) ||
                            (demo ? 'Nuova immagine' : '—')}
                      </span>
                    </td>
                    <td>
                      {res?.ok ? (
                        <Badge tone="success">{res.text}</Badge>
                      ) : !demo &&
                        r.host.can_scan &&
                        r.host.stats?.reachable &&
                        u.checked_at &&
                        !u.problem &&
                        !u.stale &&
                        !u.available ? (
                        <Badge tone="success">Aggiornato</Badge>
                      ) : !r.eligible ? (
                        <Badge tone="warning">
                          {!demo && !r.host.can_scan
                            ? 'Agent da aggiornare'
                            : !demo && !r.host.stats?.reachable
                              ? 'Host offline'
                              : u.problem ||
                                (!demo && !u.checked_at
                                  ? 'Da verificare'
                                  : u.stale
                                    ? 'Dati obsoleti'
                                    : r.host.stats?.reachable === false
                                      ? 'Host offline'
                                      : !u.available
                                        ? 'Aggiornato'
                                        : 'Container non attivo')}
                        </Badge>
                      ) : (
                        <>
                          {res && <div role="alert">{res.text}</div>}
                          <Button
                            variant="secondary"
                            disabled={scanning || preparing}
                            onClick={() => review([r])}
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
          close={() => {
            if (!demo && !started.current)
              for (const r of pending) decidePlan(r.plan, true).catch(() => {})
            confirm([])
          }}
          run={run}
        >
          {pending.map((r) => (
            <p key={r.key}>
              {r.host.name} · {r.name} →{' '}
              {shortVersion(r.c.image_update.latest_version) ||
                'Nuova immagine'}
              {r.plan?.update.dependents?.map((d) => (
                <span key={d.id}>
                  <br />
                  {d.stack && d.stack + ' / '}
                  {d.name} ·{' '}
                  {d.state === 'running'
                    ? 'Riavvio dopo verifica di rete e VPN'
                    : 'Resta fermo'}
                </span>
              ))}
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
  const target =
    !demo && filters.service.startsWith('Pilot · ')
      ? rows.find((r) => r.services.includes(filters.service))
      : null
  const service = demo || target ? '' : filters.service
  const [node, source] = demo
    ? []
    : target || filters.container
      ? (target?.key || filters.container).split(':')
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
          label="Tutti i servizi"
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
