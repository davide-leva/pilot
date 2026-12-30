import { tr, locale } from './i18n.ts'
import { Picker } from './Picker'
import React, { useEffect, useState, useRef } from 'react'
import { Button, Badge, Alert } from '@avel/ui'
import { Download, RefreshCw, Pause, Play, Search } from 'lucide-react'
import {
  list,
  containers,
  agents,
  logStream,
  scanImages,
  prepareDocker,
  decidePlan,
  operations,
} from './api'
import {
  inventory,
  imageCheck,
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
      label={tr('All hosts')}
      value={value}
      change={change}
      options={[...new Map(rows.map((r) => [r.host.id, r.host.name]))]}
    />
  )
}
export function Fleet({ page, logKey }) {
  const logs = page === 'logs'
  const previous = useRef(new Map())
  const [requesting, setRequesting] = useState(false)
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
              errors.push(tr('Services ·') + ' ' + e.message)
              return []
            })
          : [],
        logs ? agents() : [],
      ])
      await Promise.all(
        hosts.map(async (host) => {
          try {
            host.containers = await containers(host, {
              includeOffline: !logs,
            })
          } catch (e) {
            errors.push(host.name + ' · ' + e.message)
            host.readFailed = true
            host.containers = previous.current.get(host.id) || []
          }
        }),
      )
      if (!active) return
      if (!logs)
        previous.current = new Map(hosts.map((h) => [h.id, h.containers]))
      const scanning = !logs && hosts.some((h) => h.scanning)
      if (active && !logs)
        timer = setTimeout(() => reload((v) => v + 1), scanning ? 2500 : 15000)
      if (active)
        set({
          scanning,
          rows: logs
            ? logSources(nodes, hosts, services)
            : inventory(hosts, services),
          errors,
        })
    }
    load().catch((e) => {
      if (!active) return
      if (!logs) timer = setTimeout(() => reload((v) => v + 1), 15000)
      set((old) => ({
        errors: [e.message],
        rows: old?.rows?.map((row) => ({
          ...row,
          host: {
            ...row.host,
            readFailed: true,
          },
          eligible: false,
        })),
      }))
    })
    return () => {
      clearTimeout(timer)
      active = false
    }
  }, [version, logs])
  async function refresh() {
    if (!logs) {
      setRequesting(true)
      try {
        const result = await scanImages()
        if (!result.hosts)
          throw Error(
            tr(
              'No agent available. Check the connection and version of the agent.',
            ),
          )
      } catch (e) {
        set((old) => ({
          ...old,
          errors: [e.message],
        }))
        return
      } finally {
        setRequesting(false)
      }
    }
    if (!logs)
      set((old) => ({
        ...old,
        scanning: true,
      }))
    reload((v) => v + 1)
  }
  return (
    <>
      <div className="heading">
        <div>
          <h1>{logs ? tr('Centralized logs') : tr('Docker Updates')}</h1>
          <p>
            {logs
              ? tr('See the host journal and Docker container logs.')
              : tr(
                  'Compare image versions and choose which container to upgrade.',
                )}
          </p>
        </div>
        <Button
          variant="secondary"
          disabled={!snapshot || requesting || snapshot.scanning}
          onClick={refresh}
        >
          <RefreshCw
            className={
              !snapshot || requesting || snapshot.scanning ? 'spin' : ''
            }
          />
          {logs
            ? tr('Reconnect')
            : requesting || snapshot?.scanning
              ? tr('Checking…')
              : tr('Check again')}
        </Button>
      </div>
      {snapshot?.errors.map((e, i) => (
        <Alert key={i} tone="danger">
          {e}
        </Alert>
      ))}
      {!snapshot ? (
        <p>{tr('Loading…')}</p>
      ) : (
        snapshot.rows &&
        (logs ? (
          <Logs rows={snapshot.rows} logKey={logKey} />
        ) : (
          <Updates
            rows={snapshot.rows}
            scanning={requesting || snapshot.scanning}
            refreshRows={() => reload((v) => v + 1)}
          />
        ))
      )}
    </>
  )
}
function checkedTime(value) {
  return new Date(value).toLocaleString(locale, {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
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
  const available = rows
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
    started.current = false
    prepare(true)
    fail('')
    const plans = []
    try {
      for (const row of items) {
        const plan = await prepareDocker(row.host.hostNodeId, 'update', {
          container: row.c.id,
        })
        plans.push({
          ...row,
          plan,
        })
        if (plan.update?.digest !== row.c.image_update.latest_version)
          throw Error(tr('Changed image. Repeat the verification.'))
        if (
          plan.update.dependents?.some((d) =>
            items.some(
              (item) => item.host.id === row.host.id && item.c.id === d.id,
            ),
          )
        )
          throw Error(
            tr(
              'Update the network owner and the images of its dependent containers separately.',
            ),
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
      status(tr('Send'))
      let result
      try {
        await followUpdate(r.plan, decidePlan, operations, status)
        result = {
          digest: r.c.image_update.latest_version,
          ok: true,
          text: tr('Verified'),
        }
      } catch (e) {
        result = {
          ok: false,
          text: e.message,
        }
      }
      report((prev) => ({
        ...prev,
        [r.key]: result,
        [r.host.id + ':' + r.name]: result,
      }))
      if (!result.ok) {
        const rest = pending.slice(i + 1)
        await Promise.allSettled(
          rest.map((item) => decidePlan(item.plan, true)),
        )
        if (rest.length)
          fail(
            tr('Sequence interrupted. The remaining updates were not started.'),
          )
        break
      }
    }
    refreshRows()
    setProgress('')
    select([])
    confirm([])
  }
  return (
    <section className="panel fleet">
      {problem && <Alert tone="danger">{problem}</Alert>}
      <div className="fleet-tools">
        <SearchBox
          label={tr('Search container or image')}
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
          {tr('Update selection (')}
          {chosen.length})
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
                    aria-label={tr('Select all updates')}
                    checked={all}
                    disabled={!eligible.length}
                    onChange={() =>
                      select(all ? [] : eligible.map((r) => r.key))
                    }
                  />
                  Container
                </th>
                <th>{tr('Host')}</th>
                <th>{tr('Installed')}</th>
                <th>{tr('Available')}</th>
                <th>{tr('Action')}</th>
              </tr>
            </thead>
            <tbody>
              {visible.map((r) => {
                const { c, key } = r,
                  u = imageCheck(c),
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
                          tr('Select') +
                          ' ' +
                          r.name +
                          (' ' + tr('on') + ' ') +
                          r.host.name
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
                    <td data-label="Host">
                      {r.host.name}
                      {u.checked_at && (
                        <time
                          className="image-checked"
                          dateTime={u.checked_at}
                          title={
                            u.stale
                              ? tr('Last available data')
                              : tr('Last Verification')
                          }
                        >
                          {checkedTime(u.checked_at)}
                        </time>
                      )}
                    </td>
                    <td data-label="Installata">
                      <span title={done ? u.latest_version : current}>
                        {shortVersion(done ? u.latest_version : current)}
                      </span>
                    </td>
                    <td data-label="Disponibile">
                      <span title={u.latest_version}>
                        {done ? '—' : shortVersion(u.latest_version) || '—'}
                      </span>
                    </td>
                    <td>
                      {r.host.readFailed ? (
                        <Badge tone="warning">
                          {tr('Last available data')}
                        </Badge>
                      ) : res?.ok ? (
                        <Badge tone="success">{res.text}</Badge>
                      ) : r.host.can_scan &&
                        r.host.stats?.reachable &&
                        u.checked_at &&
                        !u.problem &&
                        !u.stale &&
                        !u.available ? (
                        <Badge tone="success">{tr('Updated')}</Badge>
                      ) : !r.eligible ? (
                        <Badge tone="warning">
                          {!r.host.can_scan
                            ? tr('Agent update required')
                            : !r.host.stats?.reachable
                              ? 'Host offline'
                              : u.problem ||
                                (!u.checked_at
                                  ? r.host.scanning
                                    ? tr('Checking…')
                                    : tr('Waiting for verification')
                                  : u.stale
                                    ? tr('Last available data')
                                    : r.host.stats?.reachable === false
                                      ? 'Host offline'
                                      : !u.available
                                        ? tr('Updated')
                                        : tr('Inactive container'))}
                        </Badge>
                      ) : (
                        <>
                          {res && <div role="alert">{res.text}</div>}
                          <Button
                            variant="secondary"
                            disabled={scanning || preparing}
                            onClick={() => review([r])}
                          >
                            {res ? tr('Retry') : tr('Refresh')}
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
            ? tr('No results for selected filters.')
            : tr('No update reported by available hosts.')}
        </p>
      )}
      {pending.length > 0 && (
        <Confirm
          title={tr('Update images?')}
          description={tr(
            'Selected containers could reboot and temporarily stop services.',
          )}
          action={tr('Confirm update')}
          close={() => {
            if (!started.current)
              for (const r of pending) decidePlan(r.plan, true).catch(() => {})
            confirm([])
          }}
          run={run}
        >
          {pending.map((r) => (
            <p key={r.key}>
              {r.host.name} · {r.name} →{' '}
              {shortVersion(r.c.image_update.latest_version) || tr('New image')}
              {r.plan?.update.dependents?.map((d) => (
                <span key={d.id}>
                  <br />
                  {d.stack && d.stack + ' / '}
                  {d.name} ·{' '}
                  {d.state === 'running'
                    ? tr('Reboot after network and VPN verification')
                    : tr('Stay stopped')}
                </span>
              ))}
            </p>
          ))}
          {progress && (
            <p role="status">
              {tr('Update of')} {progress}…
            </p>
          )}
        </Confirm>
      )}
    </section>
  )
}
const empty = {
  host: '',
  container: '',
  service: '',
  level: '',
  query: '',
}
function Logs({ rows, logKey }) {
  const [filters, set] = useState(() =>
      logKey
        ? {
            ...empty,
            container: logKey,
            host: logKey.split(':')[0],
          }
        : empty,
    ),
    [entries, write] = useState([]),
    [paused, pause] = useState(null),
    [error, fail] = useState(''),
    [connected, connect] = useState(false),
    [archive, enableArchive] = useState(false),
    [tail, setTail] = useState(100),
    [warning, warn] = useState('')
  const target = filters.service.startsWith('Pilot · ')
    ? rows.find((r) => r.services.includes(filters.service))
    : null
  const service = target ? '' : filters.service
  const [node, source] =
    target || filters.container
      ? (target?.key || filters.container).split(':')
      : [filters.host]
  useEffect(() => {
    const controller = new AbortController()
    const append = (batch) => write((old) => mergeLogs(old, batch))
    if (!rows.length) return
    if (source && !rows.some((r) => r.key === node + ':' + source)) {
      write([])
      fail(
        tr(
          'Source absent from inventory. Clear filters or update the connection.',
        ),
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
        tr(
          'Interrupted connection or agent not available. Automatic connection…',
        ),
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
        ? {
            service: '',
            container: '',
          }
        : key === 'service'
          ? {
              container: '',
            }
          : {}),
    })
  return (
    <section className="panel fleet">
      <div className="fleet-tools">
        <SearchBox
          label={tr('Search in logs')}
          value={filters.query}
          change={change('query')}
        />
        <Badge tone={paused || !connected ? 'neutral' : 'success'}>
          {paused
            ? tr('Paused')
            : connected
              ? tr('Live')
              : error
                ? tr('Disconnected')
                : tr('Pending')}
        </Badge>
        <Button
          variant="secondary"
          disabled={!connected && !paused}
          onClick={() => pause(paused ? null : entries)}
        >
          {paused ? <Play /> : <Pause />}
          {paused ? tr('Resume') : tr('Pause')}
        </Button>
      </div>
      <div className="fleet-tools log-filters">
        <Hosts rows={rows} value={filters.host} change={change('host')} />
        <Select
          label={tr('All services')}
          options={[...new Set(scoped.flatMap((r) => r.services))]
            .sort()
            .map((s) => [s, s])}
          value={filters.service}
          change={change('service')}
        />
        <Select
          label={tr('All sources [origins]')}
          options={scoped
            .filter(
              (r) => !filters.service || r.services.includes(filters.service),
            )
            .map((r) => [r.key, r.name + ' · ' + r.host.name])}
          value={filters.container}
          change={change('container')}
        />
        <Select
          label={tr('All levels')}
          options={['debug', 'info', 'warn', 'error', 'fatal'].map((l) => [
            l,
            l.toUpperCase(),
          ])}
          value={filters.level}
          change={change('level')}
        />
        <Button variant="ghost" onClick={() => set(empty)}>
          {tr('Reset filters')}
        </Button>
      </div>
      {warning && <Alert tone="warning">{warning}</Alert>}
      {error && <Alert tone="danger">{error}</Alert>}
      {!rows.length && <p>{tr('No registered agent.')}</p>}
      <div className="log-meta">
        {visible.length} {tr('· Newest messages in the top')}
        {''}
        {archive && (
          <Button
            variant="ghost"
            onClick={() => setTail(tail === 100 ? 500 : 100)}
          >
            {tail === 100
              ? tr('Historical 24 hours · up to 500')
              : tr('Last 100')}
          </Button>
        )}
      </div>
      <div className="log-list">
        {visible.map((r, i) => (
          <div
            className="log-entry"
            key={r.key + ':' + (r.id || r.time + ':' + i)}
          >
            <time title={new Date(r.time).toLocaleString(locale)}>
              {new Date(r.time).toLocaleTimeString(locale)}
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
              ? tr('No message corresponds to the filters.')
              : tr('No message available.')}
          </p>
        )}
      </div>
    </section>
  )
}
