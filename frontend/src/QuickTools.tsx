import { resourceProvider, providerNames } from './providers.ts'
import { tr, locale } from './i18n.ts'
import React, { useEffect, useRef, useState } from 'react'
import {
  Button,
  Alert,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import { Bell, Search, ChevronRight } from 'lucide-react'
import {
  list,
  containers,
  notifications,
  catalogResources,
  providerList,
} from './api'
import { Tabs } from './NetworkTools'
import './tools.css'
async function indexPilot(add) {
  let incomplete = false
  async function load(task) {
    try {
      await task()
    } catch {
      incomplete = true
    }
  }
  await Promise.all([
    load(async () =>
      add(
        (await list('services')).map((s) => [
          'services/' + s.id,
          s.name,
          tr('Services'),
          s.domain,
        ]),
      ),
    ),
    load(async () =>
      add(
        (await list('network')).map((n) => [
          'network/host/' + n.id,
          n.name,
          'Host',
          n.address,
        ]),
      ),
    ),
    load(async () =>
      add(
        (await list('topology')).devices.map((d) => [
          'network?device=' + encodeURIComponent(d.id),
          d.name,
          tr('Topology'),
          d.address,
        ]),
      ),
    ),
    load(async () => {
      const queue = await list('docker')
      await Promise.all(
        Array.from(
          {
            length: 4,
          },
          async () => {
            while (queue.length) {
              const h = queue.shift()
              await load(async () =>
                add(
                  (await containers(h)).map((c) => [
                    'docker/container/' + h.id + '/' + c.id,
                    c.names?.[0]?.replace(/^\//, '') || c.id,
                    'Container',
                    h.name + ' · ' + c.image,
                  ]),
                ),
              )
            }
          },
        ),
      )
    }),
    load(async () => {
      const providers = await providerList()
      await Promise.all(
        ['records', 'routes', 'certs', 'locations', 'redirects', 'streams'].map(
          (kind) =>
            load(async () => {
              const p = providers.find(
                (v) => v.kind === resourceProvider(kind, providers),
              )
              if (kind === 'records'
                ? !providers.some((v) => v.counts?.records != null)
                : p?.status !== 'ready' && p?.counts?.[kind] == null) return
              const rows = await catalogResources(kind, kind === 'records' || p.status !== 'ready')
              add(
                rows
                  .map((r) => {
                    const label = r.domain || r.name || r.listen || r.path
                    return (
                      label && [
                        'resources/' + kind + '?q=' + encodeURIComponent(label),
                        String(label),
                        {
                          records: providerNames[r.provider] || 'DNS',
                          routes: 'Proxy',
                          certs: tr('Certificates'),
                          locations: tr('Paths'),
                          redirects: 'Redirect',
                          streams: 'Stream',
                        }[kind],
                      ]
                    )
                  })
                  .filter(Boolean),
              )
            }),
        ),
      )
    }),
  ])
  return incomplete
}
function Finder({ groups, close }) {
  const [rows, set] = useState(() => [
    ...groups.flatMap(([label, links]) =>
      links.map(([path, title]) => [path, title, label]),
    ),
    ['dashboard', tr('Overview'), 'Pilot'],
    ['settings', tr('Settings'), 'Pilot'],
    ['docker/volumes', tr('Volumes'), 'Docker'],
    [
      'docker/shared',
      tr('Network dependencies'),
      'Docker',
      tr('Shared networks'),
    ],
    ['network/ports', tr('Ports'), tr('Network')],
    ['network/router', 'Router', tr('Network'), 'FRITZ!Box · NX200'],
  ])
  const [q, query] = useState(''),
    [cursor, select] = useState(0),
    [status, info] = useState(tr('Search in resources…'))
  useEffect(() => {
    let active = true
    indexPilot((items) => {
      if (active) set((prev) => prev.concat(items))
    }).then((partial) => {
      if (active) info(partial ? tr('Some sources are not available.') : '')
    })
    return () => {
      active = false
    }
  }, [])
  const terms = q.trim().toLowerCase().split(/\s+/)
  const matches = rows.filter((r) =>
    terms.every((t) => r.slice(1).join(' ').toLowerCase().includes(t)),
  )
  useEffect(() => {
    document.getElementById('pilot-hit-' + cursor)?.scrollIntoView({
      block: 'nearest',
    })
  }, [cursor, q])
  return (
    <>
      <DialogTitle className="finder-title">{tr('Global search')}</DialogTitle>
      <div className="finder-input">
        <Search aria-hidden="true" />
        <input
          autoFocus
          type="search"
          aria-label={tr('Search Pilot')}
          placeholder={tr('Search Pilot…')}
          value={q}
          onChange={(e) => {
            query(e.target.value)
            select(0)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && matches[cursor]) {
              document.getElementById('pilot-hit-' + cursor)?.click()
            }
            if (['ArrowDown', 'ArrowUp'].includes(e.key)) {
              e.preventDefault()
              select(
                Math.max(
                  0,
                  Math.min(
                    matches.length - 1,
                    cursor + (e.key === 'ArrowDown' ? 1 : -1),
                  ),
                ),
              )
            }
          }}
        />
      </div>
      <div className="tool-list">
        {status && <small role="status">{status}</small>}
        {!matches.length && !status.startsWith(tr('Search [noun]')) && (
          <p>{tr('No results.')}</p>
        )}
        {matches.map(([path, name, kind, detail], i) => (
          <a
            id={'pilot-hit-' + i}
            key={path + i}
            href={'#/' + path}
            className="tool-item"
            data-active={cursor === i}
            onClick={close}
          >
            <div className="tool-row">
              <strong>{name}</strong>
              <ChevronRight />
            </div>
            <small>{[kind, detail].filter(Boolean).join(' · ')}</small>
          </a>
        ))}
      </div>
      <DialogDescription className="finder-keys">
        <span>
          <kbd>↑</kbd> <kbd>↓</kbd> {tr('Navigate')}
        </span>
        <span>
          <kbd>↵</kbd> {tr('Open')}
        </span>
        <span>
          <kbd>Esc</kbd> {tr('Close')}
        </span>
      </DialogDescription>
    </>
  )
}
async function feed(through) {
  return notifications(through)
}
export function QuickTools({ groups }) {
  const [mode, show] = useState(''),
    [events, set] = useState([]),
    [activity, log] = useState([]),
    [filter, choose] = useState('all'),
    [error, fail] = useState(''),
    [pending, wait] = useState(false)
  const seq = useRef(0),
    marking = useRef(false)
  async function refresh(through?: number) {
    const token = ++seq.current
    try {
      const rows = await feed(through)
      if (seq.current === token) {
        set(rows)
        fail('')
      }
    } catch (e) {
      if (token === seq.current) fail(e.message)
    }
  }
  useEffect(() => {
    function shortcut(e) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        if (!document.querySelector('[role=dialog]')) show('search')
      }
    }
    document.addEventListener('keydown', shortcut)
    refresh()
    const timer = setInterval(() => {
      if (!document.hidden && !marking.current) refresh()
    }, 60000)
    return () => {
      document.removeEventListener('keydown', shortcut)
      clearInterval(timer)
    }
  }, [])
  useEffect(() => {
    if (mode !== 'bell') return
    let active = true
    if (!marking.current) refresh()
    list('activities')
      .then((r) => {
        if (active) log(r)
      })
      .catch(() => {
        if (active) log(null)
      })
    return () => {
      active = false
    }
  }, [mode])
  const unread = events.filter((e) => e.unread).length
  const entries =
    filter === 'activity'
      ? activity
      : events.filter((e) => filter === 'all' || filter === e.kind)
  const close = () => show('')
  return (
    <>
      <Button
        variant="ghost"
        title={tr('Global search (Ctrl+K)')}
        aria-label={tr('Global search')}
        onClick={() => show('search')}
      >
        <Search />
      </Button>
      <Button
        variant="ghost"
        className="tool-bell"
        title={tr('Notification center')}
        aria-label={
          tr('Notification center ·') +
          ' ' +
          unread +
          (' ' + tr('unread [feminine]'))
        }
        onClick={() => {
          choose('all')
          show('bell')
        }}
      >
        <Bell />
        {unread > 0 && <b>{unread}</b>}
      </Button>
      <Dialog
        open={!!mode}
        onOpenChange={(v) => {
          if (!v) close()
        }}
      >
        <DialogContent
          className={mode === 'search' ? 'pilot-finder' : 'pilot-notifications'}
        >
          {mode === 'search' ? (
            <Finder groups={groups} close={close} />
          ) : (
            <>
              <DialogTitle>{tr('Notification center')}</DialogTitle>
              <DialogDescription>
                {tr('Last 100 monitoring events ·')} {unread} {tr('unread')}
              </DialogDescription>
              <Tabs
                items={{
                  all: tr('All [masculine plural]'),
                  alert: tr('Alerts'),
                  recovery: tr('Restores'),
                  activity: tr('Activity'),
                }}
                value={filter}
                select={choose}
              />
              {error && <Alert tone="danger">{error}</Alert>}
              <div className="tool-list" key={filter}>
                {!entries ? (
                  <p>{tr('Activities not available.')}</p>
                ) : entries.length === 0 ? (
                  <p>{tr('No event in this section.')}</p>
                ) : (
                  entries.map((e, i) => (
                    <div
                      className="tool-item"
                      data-unread={e.unread}
                      key={e.id ?? i}
                    >
                      <small>
                        {[
                          e.unread ? tr('● New') : '',
                          {
                            alert: tr('Warning'),
                            recovery: tr('Recovery'),
                            config: tr('Configuration'),
                          }[e.kind] || tr('Activity'),
                          e.channel,
                          e.delivery === 'failed' ? tr('Send failed') : '',
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                      </small>
                      <strong>{e.message || e.title}</strong>
                      <small>
                        {[
                          e.resource,
                          (e.occurred_at || e.started_at) &&
                            new Date(
                              e.occurred_at || e.started_at,
                            ).toLocaleString(locale),
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                      </small>
                    </div>
                  ))
                )}
              </div>
              <div className="tool-row">
                <a
                  className="host-link"
                  href={'#/monitor/events'}
                  onClick={close}
                >
                  {tr('Monitoring')}
                </a>
                <Button
                  variant="secondary"
                  disabled={!unread || pending}
                  onClick={async () => {
                    marking.current = true
                    wait(true)
                    await refresh(events[0].id)
                    wait(false)
                    marking.current = false
                  }}
                >
                  {tr('Mark all as read')}
                </Button>
              </div>
            </>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}
