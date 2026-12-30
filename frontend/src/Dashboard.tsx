import { tr, locale } from './i18n.ts'
import { extraPanels, ExtraPanel } from './DashboardPanels'
import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Alert, Badge, Button } from '@avel/ui'
import {
  SeparatorHorizontal,
  GripVertical,
  Settings,
  ArrowLeft,
  PanelRightOpen,
  PanelRightClose,
  X,
  Boxes,
  ChevronRight,
  Clock,
  Container,
  Cpu,
  Database,
  Globe,
  HardDrive,
  Link2,
  MemoryStick,
  Network,
  RadioTower,
  RotateCcw,
  Server,
  ServerOff,
  ShieldCheck,
  SlidersHorizontal,
  TriangleAlert,
  Wrench,
  Activity,
  GitCompareArrows,
} from 'lucide-react'
import { dashboardLayout } from './api'
import { cardSource, cardOptions, cardRows } from './dashboardFilters'
import { useDashboardSources } from './useDashboardSources'
import { AgentSummary } from './ServerHome'
import { percent, bytes } from './dockerData'
import { serviceState } from './operations'
import { RouterIcon } from './RouterForm'
import { routerName } from './router'
import { placePanels } from './dashboardGrid'
import './dashboard.css'
const metrics = {
  services: [tr('Services'), Boxes],
  hosts: [tr('Docker hosts'), Server],
  dns: [tr('DNS records'), Globe],
  certs: [tr('Certificates'), ShieldCheck],
  containers: ['Container', Container],
  proxy: [tr('Record Proxy'), Network],
  cpu: [tr('Average CPU'), Cpu],
  memory: [tr('Memory usage'), MemoryStick],
  disk: [tr('Disk usage'), HardDrive],
  offline: ['Host offline', ServerOff],
  maintenance: [tr('Under maintenance'), Wrench],
}
const panels = {
  ...extraPanels,
  providers: ['Provider', Link2],
  activity: [tr('Recent activities'), Clock],
  catalog: [tr('List of services'), Boxes],
  agents: ['Agent', RadioTower],
  hostStatus: [tr('Host status'), Activity],
  review: [tr('Needs review'), GitCompareArrows],
  updates: [tr('Image updates'), Container],
  resources: [tr('Consumption per host'), Database],
  issues: [tr('Services with problems'), TriangleAlert],
  maintenanceList: [tr('Active maintenance windows'), Wrench],
  router: [tr('Routers and devices'), Network],
}
const isSeparator = (id) => /^separator-(metrics|panels)-[1-9][0-9]*$/.test(id)
const isMetric = (id) =>
  Object.hasOwn(metrics, id) || id.startsWith('separator-metrics-')
const isWide = (id) => widePanels.has(id) || isSeparator(id)
const widePanels = new Set(['uptime', 'hostStatus'])
function cardSize(id, widths) {
  if (isSeparator(id))
    return {
      minWidth: 4,
      width: 4,
    }
  const minWidth = widePanels.has(id) ? 2 : 1
  const width = widths?.[id] ?? (widePanels.has(id) ? 4 : 1)
  return {
    minWidth,
    width,
  }
}
const defaults = [
  'services',
  'hosts',
  'dns',
  'certs',
  'hostStatus',
  'providers',
  'activity',
  'catalog',
  'agents',
]
const options = [
  ...defaults,
  ...[
    'containers',
    'proxy',
    'cpu',
    'memory',
    'disk',
    'offline',
    'maintenance',
    'resources',
    'issues',
    'maintenanceList',
    'router',
    ...Object.keys(extraPanels),
  ].filter((k) => !defaults.includes(k)),
]
const normalize = (cards) => {
  const valid = Array.isArray(cards)
    ? [...new Set(cards.filter((k) => options.includes(k) || isSeparator(k)))]
    : []
  return valid.length ? valid : defaults
}
export function useDashboard(enabled) {
  const [saved, set] = useState(null)
  const [columns, assign] = useState({})
  const [widths, resize] = useState({})
  const [draft, configure] = useState({})
  const [editing, openSettings] = useState(null)
  const cards = saved?.cards
  function restore(value) {
    set({
      cards: normalize(value.cards),
      settings: value.settings,
      columns: value.columns ?? {},
      widths: value.widths ?? {},
    })
  }
  const [order, arrange] = useState(null)
  const [error, fail] = useState('')
  const [retry, reload] = useState(0)
  useEffect(() => {
    if (!enabled) return
    let active = true
    dashboardLayout().then(
      (value) => {
        if (active) restore(value)
      },
      () => {
        if (active) fail(tr('Impossible to load your preferences.'))
      },
    )
    return () => {
      active = false
    }
  }, [enabled, retry])
  return {
    cards,
    settings: order ? draft : saved?.settings || {},
    columns: order ? columns : saved?.columns,
    assign,
    widths: order ? widths : saved?.widths,
    resize,
    configure,
    editing,
    openSettings,
    start: () => {
      assign(saved.columns)
      resize(saved.widths)
      configure(saved.settings)
      openSettings(null)
      arrange(cards)
    },
    order,
    arrange,
    error,
    retry: () => {
      fail('')
      reload((v) => v + 1)
    },
    save: async (next) => {
      restore(
        await dashboardLayout({
          cards: next.join() === defaults.join() ? [] : next,
          columns: Object.fromEntries(
            Object.entries(columns).filter(([id]) => next.includes(id)),
          ),
          widths: Object.fromEntries(
            Object.entries(widths).filter(([id]) => next.includes(id)),
          ),
          settings: Object.fromEntries(
            Object.entries(draft).filter(([id]) => next.includes(id)),
          ),
        }),
      )
    },
  }
}
export function Customize({ layout }) {
  if (layout.error)
    return (
      <Button variant="secondary" onClick={layout.retry}>
        {tr('Reload preferences')}
      </Button>
    )
  if (layout.order) return null
  return (
    <Button
      id="dashboard-customize"
      variant="secondary"
      disabled={!layout.cards}
      onClick={layout.start}
    >
      <SlidersHorizontal />
      {tr('Customize')}
    </Button>
  )
}
function CardSettings({ id, sources, layout, busy }) {
  const { title, singular, all, items, loading } = cardOptions(id, sources)
  const [query, search] = useState('')
  const ids = layout.settings[id]
  const selected = new Set(ids ?? items?.map((item) => item.id))
  const matches = items?.filter((item) =>
    [item.name, item.detail]
      .join(' ')
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  )
  function change(next) {
    const settings = {
      ...layout.settings,
    }
    if (next == null) delete settings[id]
    else settings[id] = [...next]
    layout.configure(settings)
  }
  return (
    <div className="dashboard-settings">
      <button className="host-link" onClick={() => layout.openSettings(null)}>
        <ArrowLeft /> {isMetric(id) ? tr('Indicators') : tr('Panels')}
      </button>
      <h3>{(metrics[id] || panels[id])[0]}</h3>
      <p>
        {title} {tr('to be included in the card')}
      </p>
      <div className="dashboard-option">
        <label>
          <input
            type="checkbox"
            checked={!ids}
            disabled={busy}
            onChange={(e) => change(e.target.checked ? null : [])}
          />
          {all}
        </label>
      </div>
      <input
        className="avel-input"
        type="search"
        autoFocus
        aria-label={tr('Search') + ' ' + singular}
        placeholder={
          cardSource[id] === 'services'
            ? tr('Search by name or domain')
            : tr('Search') + ' ' + singular
        }
        value={query}
        onChange={(e) => search(e.target.value)}
      />
      <small>
        {items?.filter((s) => selected.has(s.id)).length ?? 0} {tr('of')}{' '}
        {items?.length ?? 0} {tr('selected')}
      </small>
      <div className="dashboard-options">
        {loading ? (
          <p>{tr('Loading…')}</p>
        ) : !items ? (
          <p>{tr('List not available.')}</p>
        ) : !matches.length ? (
          <p>{tr('No results.')}</p>
        ) : (
          matches.map((s) => (
            <div key={s.id} className="dashboard-option">
              <label>
                <input
                  type="checkbox"
                  disabled={busy}
                  checked={selected.has(s.id)}
                  onChange={(e) => {
                    if (e.target.checked) selected.add(s.id)
                    else selected.delete(s.id)
                    change(selected)
                  }}
                />
                <span>
                  {s.name}
                  {s.detail && <small>{s.detail}</small>}
                </span>
              </label>
            </div>
          ))
        )}
      </div>
    </div>
  )
}
function Sidebar({ layout, busy, wait, sources }) {
  const [tab, select] = useState('panels')
  const [collapsed, fold] = useState(false)
  const { order: active, arrange: edit, editing, openSettings } = layout
  const current = active.includes(editing) ? editing : null
  useEffect(() => {
    if (current) {
      fold(false)
      select(isMetric(current) ? 'metrics' : 'panels')
    }
  }, [current])
  useEffect(() => {
    function escape(e) {
      if (e.key === 'Escape' && !busy && !e.defaultPrevented) {
        if (current) openSettings(null)
        else edit(null)
      }
    }
    window.addEventListener('keydown', escape)
    return () => window.removeEventListener('keydown', escape)
  }, [busy, edit, current, openSettings])
  useEffect(
    () => () => {
      requestAnimationFrame(() =>
        document.getElementById('dashboard-customize')?.focus({
          preventScroll: true,
        }),
      )
    },
    [],
  )
  const [error, fail] = useState('')
  const group = tab === 'metrics' ? metrics : panels
  const selected = active.filter((k) => Object.hasOwn(group, k))
  function addSeparator() {
    let n = 1
    while (active.includes(`separator-${tab}-${n}`)) n++
    const id = `separator-${tab}-${n}`
    edit([...active, id])
    requestAnimationFrame(() => {
      document.querySelector(`[data-card="${id}"]`)?.scrollIntoView({
        block: 'center',
      })
    })
  }
  async function save() {
    fail('')
    wait(true)
    try {
      await layout.save(active)
      edit(null)
    } catch (e) {
      fail(
        tr('Could not save changes.') + ' ' + (e.message || tr('Try again.')),
      )
    } finally {
      wait(false)
    }
  }
  return (
    <aside
      aria-label={tr('Customize Overview')}
      className={'dashboard-editor' + (collapsed ? ' collapsed' : '')}
    >
      <div className="dashboard-editor-title">
        <SlidersHorizontal />
        <h2>{tr('Customize')}</h2>
        <button
          className="dashboard-fold"
          aria-expanded={!collapsed}
          aria-label={collapsed ? tr('Show list') : tr('Hide list')}
          title={collapsed ? tr('Show list') : tr('Hide list')}
          onClick={() => fold(!collapsed)}
        >
          {collapsed ? <PanelRightOpen /> : <PanelRightClose />}
        </button>
        <button
          disabled={busy}
          aria-label={tr('Restore default')}
          title={tr('Restore default')}
          onClick={() => {
            layout.assign({})
            layout.resize({})
            layout.configure({})
            openSettings(null)
            edit(defaults)
            fail('')
          }}
        >
          <RotateCcw /> {tr('Restore')}
        </button>
      </div>
      {current ? (
        <CardSettings
          key={current}
          id={current}
          sources={sources}
          layout={layout}
          busy={busy}
        />
      ) : (
        <>
          <p>
            {tr(
              'Drag the cards to move them and the edges to resize them. Double-click the edge to alternate maximum and minimum width. Use the gear on the card to choose which data to show.',
            )}
          </p>
          <div className="p-tabs">
            {(
              [
                ['panels', tr('Panels'), panels],
                ['metrics', tr('Indicators'), metrics],
              ] as const
            ).map(([k, label, items]) => (
              <button
                key={k}
                autoFocus={k === 'panels'}
                aria-pressed={tab === k}
                onClick={() => select(k)}
              >
                {label} ·{' '}
                {active.filter((id) => Object.hasOwn(items, id)).length}
              </button>
            ))}
          </div>
          <Button variant="secondary" disabled={busy} onClick={addSeparator}>
            <SeparatorHorizontal /> {tr('Add separator')}
          </Button>
          <div key={tab} className="dashboard-options">
            {[
              [tr('Visible'), selected],
              [
                tr('Available [plural]'),
                options.filter(
                  (k) => Object.hasOwn(group, k) && !active.includes(k),
                ),
              ],
            ].map(
              ([heading, keys]) =>
                keys.length > 0 && (
                  <React.Fragment key={heading}>
                    <h3>{heading}</h3>
                    {keys.map((k) => {
                      const [title, Icon] = group[k],
                        checked = active.includes(k)
                      return (
                        <div key={k} className="dashboard-option">
                          <label>
                            <input
                              type="checkbox"
                              disabled={busy}
                              checked={checked}
                              onChange={() =>
                                edit(
                                  checked
                                    ? active.filter((id) => id !== k)
                                    : widePanels.has(k)
                                      ? [k, ...active]
                                      : [...active, k],
                                )
                              }
                            />
                            <Icon />
                            {title}
                          </label>
                        </div>
                      )
                    })}
                  </React.Fragment>
                ),
            )}
          </div>
        </>
      )}
      {(!active.length || error) && (
        <Alert tone="warning">{error || tr('Select at least one card.')}</Alert>
      )}
      <footer>
        <Button variant="secondary" disabled={busy} onClick={() => edit(null)}>
          {tr('Cancel')}
        </Button>
        <Button disabled={busy || !active.length} onClick={save}>
          {busy ? tr('Saving…') : tr('Save')}
        </Button>
      </footer>
    </aside>
  )
}
function RouterPanel({ status, devices }) {
  const { router, snapshot, error } = status || {}
  return (
    <section className="panel">
      <div className="line">
        <Network />
        <h2>{tr('Routers and devices')}</h2>
      </div>
      {!status ? (
        <p>{tr('Loading…')}</p>
      ) : status.failed ? (
        <p>{tr('Router not available.')}</p>
      ) : !router ? (
        <a className="host-link" href="#/settings/router">
          {tr('Connect router')}
        </a>
      ) : (
        <>
          <a className="summary-line" href="#/network/router">
            <RouterIcon router={router} />
            <strong>{routerName(router)}</strong>
            <ChevronRight />
          </a>
          <a className="summary-line" href="#/network">
            <strong>{tr('Connected devices')}</strong>
            <span>{devices?.length ?? '—'}</span>
            <ChevronRight />
          </a>
          <small>
            {error ? tr('Reading not updated ·') + ' ' : ''}
            {snapshot
              ? tr('Last reading ·') +
                ' ' +
                new Date(snapshot.checked_at).toLocaleString(locale)
              : tr('Waiting for the first reading')}
          </small>
        </>
      )}
    </section>
  )
}
function ServicePanel({ id, services }) {
  const [title, Icon] = panels[id]
  const rows = services?.filter((s) =>
    id === 'issues'
      ? serviceState(s)[1] === 'danger' ||
        (!s.maintenance && s.status?.code === 'degraded' && s.enabled !== false)
      : s.maintenance,
  )
  return (
    <section className="panel">
      <div className="line">
        <Icon />
        <h2>{title}</h2>
      </div>
      {!rows ? (
        <p>{tr('Data not available.')}</p>
      ) : !rows.length ? (
        <p>
          {id === 'issues'
            ? tr('No problem reported.')
            : tr('No active maintenance.')}
        </p>
      ) : (
        rows.map((s) => (
          <a key={s.id} className="summary-line" href={'#/services/' + s.id}>
            <strong>{s.name}</strong>
            <Badge dot tone={serviceState(s)[1]}>
              {serviceState(s)[0]}
            </Badge>
            <ChevronRight />
          </a>
        ))
      )}
    </section>
  )
}
function usage(hosts, key) {
  const measured = hosts.filter(
    (h) =>
      Number.isFinite(h.stats[key + '_usage']) &&
      (key === 'cpu' || h.stats[key + '_total'] > 0),
  )
  const total = measured.reduce(
    (n, h) => n + (key === 'cpu' ? 100 : h.stats[key + '_total']),
    0,
  )
  const used = measured.reduce((n, h) => n + h.stats[key + '_usage'], 0)
  return {
    value: total ? (100 * used) / total : null,
    caption: !total
      ? tr('No measurements')
      : key === 'cpu'
        ? measured.length === 1
          ? tr('1 measured host')
          : measured.length + (' ' + tr('Measured host'))
        : bytes(used) + ' / ' + bytes(total),
  }
}
function Resources({ hosts }) {
  return (
    <section className="panel">
      <div className="line">
        <Database />
        <h2>{tr('Consumption per host')}</h2>
      </div>
      {!hosts.length && <p>{tr('No reachable hosts.')}</p>}
      {hosts.map((h) => (
        <a key={h.id} className="dashboard-host" href={'#/docker/host/' + h.id}>
          <strong>{h.name}</strong>
          {['cpu', 'ram', 'disk'].map((key, i) => {
            const { value } = usage([h], key),
              label = ['CPU', 'RAM', tr('Disk')][i]
            return (
              <div key={key}>
                <span>
                  {label} · {percent(value)}
                </span>
                {value != null && (
                  <progress
                    aria-label={label + ' ' + h.name}
                    value={value}
                    max={100}
                  />
                )}
              </div>
            )
          })}
        </a>
      ))}
    </section>
  )
}
function ResizeEdges({ id, layout }) {
  const drag = useRef(null)
  const { width, minWidth } = cardSize(id, layout.widths)
  function resize(next) {
    if (width !== next)
      layout.resize({
        ...layout.widths,
        [id]: next,
      })
  }
  function begin(e, direction) {
    if (e.button !== 0 || !e.isPrimary) return
    e.preventDefault()
    const grid = e.currentTarget.closest('.dashboard-metrics,.dashboard-panels')
    const count = getComputedStyle(grid).gridTemplateColumns.split(' ').length
    drag.current = {
      direction,
      x: e.clientX,
      start: Math.min(count, width),
      count,
      step: grid.getBoundingClientRect().width / count,
    }
    e.currentTarget.setPointerCapture(e.pointerId)
  }
  function move(e) {
    if (!e.currentTarget.hasPointerCapture(e.pointerId) || !drag.current) return
    const { direction, x, start, count, step } = drag.current
    const delta = Math.round((direction * (e.clientX - x)) / step)
    if (count <= minWidth) return
    const next = Math.min(count, Math.max(minWidth, start + delta))
    if (next !== Math.min(count, width)) resize(next)
  }
  return [-1, 1].map((direction) => (
    <span
      key={direction}
      className={'dashboard-resize ' + (direction === 1 ? 'right' : 'left')}
      aria-hidden="true"
      title={tr('Drag to resize · Double click to expand or reduce')}
      onPointerDown={(e) => begin(e, direction)}
      onPointerMove={move}
      onDoubleClick={() =>
        resize(width >= (drag.current?.count ?? 4) ? minWidth : 4)
      }
    />
  ))
}
function Movable({ id, group, layout, children }) {
  const [over, setOver] = useState<false | 'before' | 'after'>(false)
  const index = group.indexOf(id)
  const divider = isSeparator(id)
  const title = divider
    ? tr('Separator') + ' ' + id.split('-').pop()
    : (metrics[id] || panels[id])[0]
  function move(from, to) {
    if (!group.includes(from) || !group.includes(to) || from === to) return
    const ordered = [...group]
    ordered.splice(group.indexOf(from), 1)
    ordered.splice(group.indexOf(to), 0, from)
    let i = 0
    layout.arrange(
      layout.order.map((key) => (group.includes(key) ? ordered[i++] : key)),
    )
  }
  const type = isMetric(id)
    ? 'application/pilot-metric'
    : 'application/pilot-panel'
  return (
    <div
      data-card={id}
      style={
        isMetric(id)
          ? {
              '--metric-width': cardSize(id, layout.widths).width,
            }
          : undefined
      }
      className={
        'dashboard-movable' +
        (divider ? ' dashboard-divider' : '') +
        (over ? ' drop-' + over : '')
      }
      draggable
      onDragStart={(e) => {
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData(type, id)
      }}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes(type)) {
          e.preventDefault()
          const rect = e.currentTarget.getBoundingClientRect()
          setOver(e.clientY > rect.top + rect.height / 2 ? 'after' : 'before')
        }
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver(false)
      }}
      onDrop={(e) => {
        e.preventDefault()
        setOver(false)
        const from = e.dataTransfer.getData(type)
        if (!group.includes(from) || from === id) return
        if (isMetric(id)) return move(from, id)
        const slot = e.currentTarget.closest<HTMLElement>('.dashboard-slot')
        const grid = slot.parentElement
        const rect = grid.getBoundingClientRect()
        const column = isWide(id)
          ? 1 +
            Math.floor(
              ((e.clientX - rect.left) / rect.width) *
                Number(grid.dataset.count),
            )
          : Number(slot.dataset.column)
        dropPanel(layout, grid, from, column, id, over === 'after')
      }}
    >
      <div className="dashboard-handle">
        <GripVertical />
        <strong>
          {index + 1} · {title}
        </strong>
        {divider ? (
          <hr className="dashboard-rule" />
        ) : (
          <ResizeEdges id={id} layout={layout} />
        )}
        {cardSource[id] && (
          <button
            className={layout.settings[id] ? 'filtered' : ''}
            aria-label={tr('Configure') + ' ' + title}
            title={tr('Configure') + ' ' + title}
            onClick={() => layout.openSettings(id)}
          >
            <Settings />
          </button>
        )}
        <button
          aria-label={tr('Remove') + ' ' + title}
          onClick={() =>
            layout.arrange(layout.order.filter((key) => key !== id))
          }
        >
          <X />
        </button>
      </div>
      {!divider && (
        <div inert className="dashboard-preview">
          {children}
        </div>
      )}
    </div>
  )
}

// Measure the normal page width independently of the editor sidebar.
function ScaledPreview({ children }) {
  const frame = useRef(null)
  const reference = useRef(null)
  useLayoutEffect(() => {
    const canvas = frame.current
    const resize = () => {
      const width = reference.current.clientWidth
      if (width)
        canvas.style.zoom = Math.min(
          1,
          canvas.parentElement.clientWidth / width,
        )
    }
    const observer = new ResizeObserver(resize)
    observer.observe(canvas.parentElement)
    observer.observe(reference.current)
    resize()
    return () => observer.disconnect()
  }, [])
  return (
    <>
      <div
        className="wrap dashboard-reference"
        ref={reference}
        aria-hidden="true"
      />
      <div className="dashboard-canvas" ref={frame}>
        {children}
      </div>
    </>
  )
}

// Keep neighboring cards in their current columns when a card is dragged.
function dropPanel(
  layout,
  grid,
  from,
  column,
  target?: string,
  after?: boolean,
) {
  if (!layout.order.includes(from) || (!panels[from] && !isSeparator(from)))
    return
  const next = layout.order.filter((id) => id !== from)
  const index = target ? next.indexOf(target) + Number(after) : next.length
  next.splice(index, 0, from)
  if (!isWide(from) && grid.dataset.count > 1) {
    const columns = {
      ...layout.columns,
    }
    for (const slot of grid.querySelectorAll('.dashboard-slot:not(.wide)')) {
      const id = slot.dataset.id
      if (!columns[id]) columns[id] = Number(slot.dataset.column)
    }
    if (column)
      columns[from] = Math.max(1, Math.min(Number(grid.dataset.count), column))
    layout.assign(columns)
  }
  layout.arrange(next)
}
function PanelGrid({ children, saving, layout }) {
  const grid = useRef(null)
  const [over, setOver] = useState(null)
  const editing = !!layout.order
  const { widths, columns } = layout
  const order = children.map((child) => child.key).join()
  useLayoutEffect(() => {
    const root = grid.current
    const cards = [...root.querySelectorAll(':scope > .dashboard-slot')]
    const zones = [...root.querySelectorAll(':scope > .dashboard-drop')]
    function position() {
      const count = Number(
        getComputedStyle(root).getPropertyValue('--panel-columns'),
      )
      root.dataset.count = count
      const { slots, ends } = placePanels(
        count,
        cards.map((card) => {
          const id = card.dataset.id
          return {
            ...cardSize(id, widths),
            column: columns?.[id],
            rows: Math.ceil((card.firstElementChild.offsetHeight + 16) / 4),
          }
        }),
      )
      cards.forEach((card, i) => {
        const { column, span, row, rows } = slots[i]
        card.dataset.column = column
        card.style.gridColumn = column + ' / span ' + span
        card.style.gridRow = row + ' / span ' + rows
      })
      zones.forEach((zone, i) => {
        zone.hidden = i >= count
        if (i < count) {
          zone.style.gridColumn = i + 1
          zone.style.gridRow = ends[i] + ' / span 12'
        }
      })
    }
    const observer = new ResizeObserver(position)
    cards.forEach((card) => observer.observe(card.firstElementChild))
    observer.observe(root)
    window.addEventListener('resize', position)
    position()
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', position)
    }
  }, [order, widths, columns, editing])
  return (
    <div
      inert={saving}
      ref={grid}
      className={'overview-grid dashboard-panels' + ' catalog'}
    >
      {children.map((child) => (
        <div
          key={child.key}
          data-id={child.key}
          className={'dashboard-slot' + (isWide(child.key) ? ' wide' : '')}
        >
          <div>{child}</div>
        </div>
      ))}
      {editing &&
        [1, 2, 3, 4].map((n) => (
          <div
            key={n}
            className={'dashboard-drop' + (over === n ? ' active' : '')}
            onDragOver={(e) => {
              if (e.dataTransfer.types.includes('application/pilot-panel')) {
                e.preventDefault()
                setOver(n)
              }
            }}
            onDragLeave={() => setOver(null)}
            onDrop={(e) => {
              e.preventDefault()
              setOver(null)
              dropPanel(
                layout,
                grid.current,
                e.dataTransfer.getData('application/pilot-panel'),
                n,
              )
            }}
          >
            {tr('Column')} {n} {tr('· Drag here')}
          </div>
        ))}
    </div>
  )
}
export function DashboardGrid({ layout, data, existing, counts }) {
  const [saving, wait] = useState(false)
  const cards = layout.order || layout.cards || defaults
  const sources = useDashboardSources(data, cards, layout)
  if (!layout.cards && !layout.error) return <p>{tr('Loading Overview…')}</p>
  function render(id) {
    const rows = cardRows(id, sources, layout.settings)
    const filtered = !!layout.settings[id]
    if (filtered && !rows?.length && id !== 'router') {
      const title = (metrics[id] || panels[id])[0]
      const message = !layout.settings[id].length
        ? tr('No selected item.')
        : rows === null
          ? tr('Loading…')
          : !rows
            ? tr('List not available.')
            : tr('The selected items are no longer available.')
      return (
        <section className="panel dashboard-filter-empty">
          <h2>{title}</h2>
          <p>{message}</p>
        </section>
      )
    }
    const services = cardSource[id] === 'services' ? rows : data.services
    const hosts =
      cardSource[id] === 'docker'
        ? rows?.filter((h) => h.stats?.reachable) || []
        : []
    if (id === 'catalog')
      return existing.catalog(filtered ? rows : rows?.slice(0, 6))
    if (id === 'agents')
      return <AgentSummary rows={rows} failure={sources.agentError} />
    if (existing[id]) return existing[id](rows, filtered)
    if (extraPanels[id])
      return (
        <ExtraPanel
          id={id}
          data={data}
          services={services}
          counts={counts}
          hosts={hosts}
          rows={rows}
        />
      )
    if (id === 'router')
      return <RouterPanel status={sources.router} devices={rows} />
    if (id === 'hostStatus') return <HostStatus hosts={rows} />
    if (id === 'resources') return <Resources hosts={hosts} />
    if (id === 'issues' || id === 'maintenanceList')
      return <ServicePanel id={id} services={services} />
    const metric = {
      containers: () => [
        hosts.length
          ? hosts.reduce((n, h) => n + (h.stats.num_containers ?? 0), 0)
          : '—',
        tr('Hosts within reach'),
        '#/docker',
      ],
      proxy: () => [
        (filtered ? rows.length : (counts?.routes ?? data.routes?.length)) ??
          '—',
        'Nginx Proxy Manager',
        '#/resources/routes',
      ],
      offline: () => [
        rows?.filter((h) => h.stats?.reachable === false).length ?? '—',
        tr('Host Docker not reachable'),
        '#/docker',
      ],
      maintenance: () => [
        rows?.filter((s) => s.maintenance).length ?? '—',
        tr('Maintenance services'),
        '#/services',
      ],
      usage: () => {
        const { value, caption } = usage(hosts, id === 'memory' ? 'ram' : id)
        return [percent(value), caption, '#/docker']
      },
    }
    const [title, Icon] = metrics[id]
    const [value, caption, href] = (metric[id] ?? metric.usage)()
    return (
      <a className={'panel dashboard-stat ' + id} href={href}>
        <Icon />
        <span>{title}</span>
        <strong>{value}</strong>
        <small>{caption}</small>
      </a>
    )
  }
  const top = cards.filter(isMetric),
    bottom = cards.filter((k) => !isMetric(k))
  const item = (id) =>
    layout.order ? (
      <Movable
        key={id}
        id={id}
        layout={layout}
        group={isMetric(id) ? top : bottom}
      >
        {!isSeparator(id) && render(id)}
      </Movable>
    ) : isSeparator(id) ? (
      <hr key={id} className="dashboard-rule" />
    ) : metrics[id] ? (
      React.cloneElement(render(id), {
        key: id,
        style: {
          '--metric-width': cardSize(id, layout.widths).width,
        },
      })
    ) : (
      <React.Fragment key={id}>{render(id)}</React.Fragment>
    )
  const preview = (
    <>
      {!!top.length && (
        <div inert={saving} className="summary-cards dashboard-metrics">
          {top.map(item)}
        </div>
      )}
      {!!bottom.length && (
        <PanelGrid saving={saving} layout={layout}>
          {bottom.map(item)}
        </PanelGrid>
      )}
      {!cards.length && (
        <p className="panel dashboard-empty">
          {tr('Select a panel or indicator to start.')}
        </p>
      )}
    </>
  )
  if (layout.order)
    return (
      <div className="dashboard-workspace">
        <Sidebar sources={sources} layout={layout} busy={saving} wait={wait} />
        <ScaledPreview>{preview}</ScaledPreview>
      </div>
    )
  return (
    <>
      {layout.error && (
        <Alert tone="warning">
          {layout.error} {tr("I'll show the predefined cards.")}
        </Alert>
      )}
      {preview}
    </>
  )
}
function HostCapacity({ host, metric, label }) {
  const { value, caption } = usage([host], metric)
  return (
    <div className={'host-capacity ' + metric}>
      <span>
        {label}
        <b>{percent(value)}</b>
      </span>
      <div aria-hidden="true">
        <i
          style={{
            width: Math.max(0, Math.min(100, value)) + '%',
          }}
        />
      </div>
      <small>{caption}</small>
    </div>
  )
}
function HostStatus({ hosts }) {
  const live = hosts?.filter((h) => h.stats?.reachable) || []
  const aggregate = usage(live, 'cpu')
  return (
    <section className="panel host-status">
      <div className="line">
        <Server />
        <h2>{tr('Host status')}</h2>
        {hosts?.length > 0 && (
          <Badge
            dot
            tone={live.length === hosts.length ? 'success' : 'warning'}
          >
            {live.length} {tr('of')} {hosts.length} online
          </Badge>
        )}
        <a href="#/docker" className="host-link">
          Docker <ChevronRight />
        </a>
      </div>
      {!hosts?.length ? (
        <p>
          {hosts
            ? tr('No Docker hosts detected.')
            : tr('Host inventory not available.')}
        </p>
      ) : (
        <>
          {live.length > 1 && (
            <div className="host-totals">
              <span>
                <Cpu />
                {tr('Average CPU')} <b>{percent(aggregate.value)}</b>
              </span>
              <span>
                <MemoryStick />
                {tr('Memory')} <b>{usage(live, 'ram').caption}</b>
              </span>
              <span>
                <HardDrive />
                {tr('Disk')} <b>{usage(live, 'disk').caption}</b>
              </span>
            </div>
          )}
          {hosts.map((h) => {
            const online = h.stats?.reachable
            const cpu = online ? h.stats.cpu_usage : null
            return (
              <React.Fragment key={h.id}>
                <a className="host-strip" href={'#/docker/host/' + h.id}>
                  <div className="host-identity">
                    <span>
                      <Server />
                      <i
                        data-state={
                          online ? 'up' : online === false ? 'down' : 'unknown'
                        }
                      />
                    </span>
                    <div>
                      <strong>{h.name}</strong>
                      <small>{h.ipAddr || tr('IP not available')}</small>
                    </div>
                  </div>
                  <Badge
                    dot
                    tone={
                      online
                        ? 'success'
                        : online === false
                          ? 'danger'
                          : 'neutral'
                    }
                  >
                    {online
                      ? 'Online'
                      : online === false
                        ? 'Offline'
                        : tr('N/A')}
                  </Badge>
                  {online ? (
                    <>
                      <div className="host-cpu">
                        <svg viewBox="0 0 42 42" aria-hidden="true">
                          <circle cx="21" cy="21" r="17" />
                          {Number.isFinite(cpu) && (
                            <circle
                              cx="21"
                              cy="21"
                              r="17"
                              pathLength="100"
                              strokeDasharray={
                                Math.max(0, Math.min(100, cpu)) + ' 100'
                              }
                              transform="rotate(-90 21 21)"
                            />
                          )}
                        </svg>
                        <div>
                          <small>CPU</small>
                          <strong>{percent(cpu)}</strong>
                        </div>
                      </div>
                      <HostCapacity
                        host={h}
                        metric="ram"
                        label={tr('Memory')}
                      />
                      <HostCapacity host={h} metric="disk" label={tr('Disk')} />
                      <span className="host-containers">
                        <Container />
                        <strong>{h.stats.num_containers ?? '—'}</strong>{' '}
                        container
                      </span>
                    </>
                  ) : (
                    <small className="host-missing">
                      {tr('Metrics not available')}
                      {h.collected_at
                        ? ' ' +
                          tr('· Last detected') +
                          ' ' +
                          new Date(h.collected_at).toLocaleString(locale)
                        : ''}
                    </small>
                  )}
                  <ChevronRight />
                </a>
                {h.containers
                  ?.filter((c) => c.state !== 'running')
                  .map((c) => (
                    <a
                      key={c.id}
                      className="summary-line"
                      href={'#/docker/container/' + h.id + '/' + c.id}
                    >
                      <Container />
                      <strong>
                        {c.names?.[0]?.replace(/^\//, '') || c.id}
                      </strong>
                      <span>{h.name}</span>
                      <Badge tone="warning">
                        {{
                          exited: tr('Exited'),
                          paused: tr('Paused'),
                          restarting: tr('Restarting'),
                          created: tr('Created'),
                          dead: tr('Error'),
                        }[c.state] ||
                          c.state ||
                          tr('N/A')}
                      </Badge>
                      <ChevronRight />
                    </a>
                  ))}
              </React.Fragment>
            )
          })}
        </>
      )}
    </section>
  )
}
