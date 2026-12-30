import { tr, locale } from './i18n.ts'
import { focusNetwork, pveNetworks } from './pveTopology'
import { pveStates } from './pveStatus'
import { useTopology, TopologyEditor } from './TopologyEditor'
import { deviceTypes, overlay, linked } from './topology'
import { NetworkPorts } from './NetworkPorts'
import { RouterIcon } from './RouterForm'
import { RouterStatus } from './RouterStatus'
import { Picker } from './Picker'
import React, { useState, useMemo, useRef, useEffect } from 'react'
import { Alert, Badge, Button, EmptyState, GraphCanvas } from '@avel/ui'
import {
  Boxes,
  Box,
  MonitorCog,
  Wifi,
  Shield,
  Camera,
  Printer,
  Cable,
  Unlink,
  Server,
  Router,
  Network,
  HardDrive,
  Monitor,
  Plus,
  Minus,
  Scan,
  ChevronRight,
  Container,
  Globe,
} from 'lucide-react'
import { scrollMap, zoomAt } from './viewport'
import { NetworkTools, Tabs } from './NetworkTools'
import { NetworkFilter } from './NetworkFilter'
import { filterGraph } from './subnets'
import {
  defaults,
  discoveredPorts,
  discoveredViews,
  visibleTopology,
} from './discovery'
import { DiscoveryFilter } from './DiscoveryFilter'
import { topology, withRouter } from './network'
import { bytes, percent } from './dockerData'
import { Artwork } from './Artwork'
import './network.css'
const kinds = {
  ...deviceTypes,
  host: 'Host',
}
const nodeLabels = {
  ...kinds,
  vm: 'VM',
  pve: 'Proxmox VE',
  pvenet: tr('PVE network'),
  lxc: 'LXC',
}
function Device({ item }) {
  if (item.gateway) return <RouterIcon router={item.gateway} />
  const Icon =
    item.envs.length && !item.customKind && item.kind === 'host'
      ? Container
      : {
          ap: Wifi,
          firewall: Shield,
          pc: Monitor,
          printer: Printer,
          camera: Camera,
          other: Cable,
          router: Router,
          switch: Network,
          nas: HardDrive,
          vm: MonitorCog,
          pve: Boxes,
          pvenet: Network,
          lxc: Box,
          internet: Globe,
        }[item.kind] || Server
  return (
    <span className={'device ' + item.kind}>
      <Icon />
    </span>
  )
}
function Connections({ item, select, editor }) {
  return (
    <section>
      <h3>
        {tr('Links ·')} {item.neighbors.size}
      </h3>
      {[...item.neighbors].map((n) => {
        const link = item.manualLinks?.get(n.id)
        return (
          <div key={n.id} className="topology-neighbor">
            <button className="neighbor" onClick={() => select(n.id)}>
              <Device item={n} />
              <span>
                {n.name}
                <small>
                  {link
                    ? link.label || tr('Manual')
                    : item.pve?.parent === n.pve?.id && item.pve?.parent
                      ? tr('Housed on PVE')
                      : n.pve?.parent && n.pve.parent === item.pve?.id
                        ? tr('Guest PVE')
                        : item.networkLinks?.get(n.id) || tr('Automatic')}
                </small>
              </span>
              <ChevronRight />
            </button>
            {editor.editing && link && (
              <Button
                size="sm"
                variant="ghost"
                disabled={editor.busy}
                aria-label={tr('Disconnect') + ' ' + n.name}
                onClick={() =>
                  editor.set({
                    ...editor.map,
                    links: editor.map.links.filter(
                      (l) =>
                        l.source !== link.source || l.target !== link.target,
                    ),
                  })
                }
              >
                <Unlink />
              </Button>
            )}
          </div>
        )
      })}
      {!item.neighbors.size && <p>{tr('No registered connection')}</p>}
    </section>
  )
}
function RouterDetails({ item, select, editor }) {
  const { stale, checked, mobile, count } = item.gateway
  return (
    <aside className="panel host-info" aria-label={tr('Detail of router')}>
      <div className="host-heading router-heading">
        <RouterIcon router={item.gateway} />
        <small>Router</small>
        <h2>{item.name}</h2>
        <code>{item.address}</code>
        <p>
          {!checked
            ? tr('Waiting for the first reading')
            : (stale ? tr('Not updated') : tr('Last reading')) +
              ' · ' +
              new Date(checked).toLocaleString(locale)}
        </p>
        <a className="host-link" href="#/network/router">
          {tr('Detail of router')} <ChevronRight />
        </a>
      </div>
      <section>
        {mobile && (
          <>
            <div className="metric">
              <span>{tr('Mobile network')}</span>
              <strong>{mobile?.technology || '—'}</strong>
            </div>
            <div className="metric">
              <span>{tr('RSRP signals')}</span>
              <strong>
                {mobile?.rsrp != null ? mobile.rsrp + ' dBm' : '—'}
              </strong>
            </div>
          </>
        )}
        <div className="metric">
          <span>{tr('Detected devices')}</span>
          <strong>{count ?? '—'}</strong>
        </div>
      </section>
      <Connections item={item} select={select} editor={editor} />
    </aside>
  )
}
function PVEAssociation({ item, editor }) {
  const { map, editing } = editor
  const pve = item.pve
  const chosen = map?.pve_bindings?.[item.id]
  const canBind =
    editing &&
    !item.virtual &&
    !item.id.startsWith('docker-') &&
    (!item.manual ||
      ['vm', 'lxc', 'pve'].includes(item.originalKind || item.kind))
  if (!map?.pve?.length || (!pve && !canBind && !item.candidates)) return null
  const taken = new Set(Object.values(map.pve_bindings || {}))
  const candidates = item.candidates || []
  const options = map.pve.filter(
    (r) => r.kind !== 'pvenet' && (r.id === chosen || !taken.has(r.id)),
  )
  function bind(e) {
    const bindings = { ...map.pve_bindings }
    if (e.target.value) bindings[item.id] = e.target.value
    else delete bindings[item.id]
    editor.set({ ...map, pve_bindings: bindings })
  }
  return (
    <section className="topology-pve">
      <h3>Proxmox VE</h3>
      {pve && (
        <>
          <strong>
            {pve.origin} · {pve.node}
          </strong>
          {pve.vmid && (
            <span>
              {nodeLabels[pve.kind]} {pve.vmid} · {pve.name}
            </span>
          )}
          <span>
            {pve.interface
              ? [
                  pve.interface.kind,
                  pve.interface.zone,
                  pve.interface.address,
                  pve.interface.vlan && 'VLAN ' + pve.interface.vlan,
                  pve.interface.trunks && 'Trunk ' + pve.interface.trunks,
                  pve.interface.down && tr('Inactive'),
                ]
                  .filter(Boolean)
                  .join(' · ')
              : pveStates[pve.status] || pve.status || tr('Unknown state')}
            {pve.stale && ' ' + tr('· Stale data')}
          </span>
          {!item.virtual && (
            <small>
              {chosen
                ? tr('Association confirmed')
                : tr('Automatic Association')}
            </small>
          )}
          <a className="host-link" href="#/pve">
            {tr('Inventory Proxmox VE')} <ChevronRight />
          </a>
        </>
      )}
      {candidates.length > 0 && (
        <p>
          {tr('Ambiguous association.')}{' '}
          {editing
            ? tr('Choose the PVE resource and save topology.')
            : tr('Open Edit topology to confirm it.')}
        </p>
      )}
      {canBind && (
        <label>
          {tr('PVE resource')}
          <select value={chosen || ''} disabled={editor.busy} onChange={bind}>
            <option value="">{tr('Automatic [feminine]')}</option>
            <option value="none">{tr('No association')}</option>
            {[
              ...candidates,
              ...options.filter((r) => !candidates.includes(r)),
            ].map((r) => (
              <option value={r.id} key={r.id}>
                {r.origin} · {r.node}
                {r.vmid
                  ? ' · ' + nodeLabels[r.kind] + ' ' + r.vmid + ' ' + r.name
                  : ''}
              </option>
            ))}
          </select>
        </label>
      )}
    </section>
  )
}

function Details({ item, select, editor, unavailable, views, active, choose }) {
  if (item.gateway)
    return <RouterDetails item={item} select={select} editor={editor} />
  if (item.virtual)
    return (
      <aside className="panel host-info" aria-label={tr('Details Proxmox VE')}>
        <div className="host-heading">
          <small>
            {nodeLabels[item.kind]} {tr('· PVE Inventory')}
          </small>
          <h2>{item.name}</h2>
        </div>
        <PVEAssociation item={item} editor={editor} />
        <Connections item={item} select={select} editor={editor} />
      </aside>
    )
  if (item.manual)
    return (
      <aside
        className="panel host-info"
        aria-label={tr('Detail of the device')}
      >
        <div className="host-heading">
          <small>
            {kinds[item.kind]} {tr('· Manual')}
          </small>
          <h2>{item.name}</h2>
          <code>{item.address || tr('Without IP address')}</code>
          {item.cidr && <p>{item.cidr}</p>}
        </div>
        <PVEAssociation item={item} editor={editor} />
        {item.notes && <p>{item.notes}</p>}
        <Connections item={item} select={select} editor={editor} />
      </aside>
    )
  return (
    <aside className="panel host-info" aria-label={tr('Detail of host')}>
      <div className="host-heading">
        {item.envs.length === 1 && (
          <Artwork
            kind="docker"
            id="network-host"
            containerCount={item.envs[0].stats?.num_containers}
          />
        )}
        <small>
          {kinds[item.kind] || item.kind}
          {item.envs.length > 0 && ' · Docker'}
        </small>
        <h2>{item.name}</h2>
        <p>
          {!item.online
            ? 'Agent offline'
            : item.fresh
              ? tr('Active agent')
              : tr('Waiting for recent data')}
          {item.collected_at &&
            ' · ' + new Date(item.collected_at).toLocaleString(locale)}
        </p>
        <code>{item.address || tr('Address not available')}</code>
        <a className="host-link" href={'#/network/host/' + item.id}>
          {tr('Detail of host')} <ChevronRight />
        </a>
      </div>
      <PVEAssociation item={item} editor={editor} />
      {item.notes && <p>{item.notes}</p>}
      {views.length > 0 && (
        <section>
          <h3>
            {tr('Host Networks ·')} {views.length}
          </h3>
          {views.map((v) => (
            <button
              key={v.key}
              className="membership"
              aria-pressed={active === v}
              onClick={() => choose(v.key)}
            >
              <Network />
              <span>
                {v.name}
                <code>{v.members.get(item.id).join(', ')}</code>
                {v.tunnel && (
                  <small>
                    {v.port.technology} ·{' '}
                    {v.port.link_up
                      ? tr('Active interface')
                      : tr('Inactive interface')}
                  </small>
                )}
              </span>
              <ChevronRight />
            </button>
          ))}
          {views
            .filter(
              (v) =>
                v.tunnel &&
                v.port.host === item.id &&
                (!active || active === v),
            )
            .map((v) => (
              <details className="vpn-routes" key={v.key} open={active === v}>
                <summary>
                  {v.name} {tr('· Routes')}{' '}
                  {v.family === 'ipv4' ? 'IPv4' : 'IPv6'} ({v.routes.length})
                </summary>
                {v.routes.map((route) => (
                  <code key={route}>{route}</code>
                ))}
              </details>
            ))}
        </section>
      )}
      {item.envs.map((env) => {
        const stats = env.stats
        return (
          <section key={env.id}>
            <div className="line">
              <h3>{item.envs.length > 1 ? env.name : 'Docker'}</h3>
              {stats && (
                <Badge tone={stats.reachable ? 'success' : 'danger'}>
                  {stats.reachable ? 'Online' : 'Offline'}
                </Badge>
              )}
            </div>
            {stats?.reachable ? (
              <>
                <div className="metric">
                  <span>{tr('Container')}</span>
                  <strong>{stats.num_containers}</strong>
                </div>
                <Meter
                  label="CPU"
                  value={stats.cpu_usage}
                  text={percent(stats.cpu_usage)}
                />
                <Meter
                  label="RAM"
                  value={(100 * stats.ram_usage) / stats.ram_total}
                  text={bytes(stats.ram_usage) + ' / ' + bytes(stats.ram_total)}
                />
              </>
            ) : (
              <p>{stats?.message || tr('Metrics not available')}</p>
            )}
          </section>
        )
      })}
      <Connections item={item} select={select} editor={editor} />
      <section>
        <h3>
          {tr('Services')} {unavailable ? '' : '· ' + item.services.length}
        </h3>
        {unavailable ? (
          <p>{tr('List not available')}</p>
        ) : item.services.length ? (
          item.services.map((s) => (
            <div className="metric" key={s.id}>
              <a className="host-link" href={'#/services/' + s.id}>
                {s.name}
              </a>
              <span>{s.domain}</span>
            </div>
          ))
        ) : (
          <p>{tr('No associated service')}</p>
        )}
      </section>
    </aside>
  )
}
function Meter({ label, value, text }) {
  return (
    <div>
      <div className="metric">
        <span>{label}</span>
        <strong>{text}</strong>
      </div>
      {Number.isFinite(value) && (
        <progress aria-label={label} max="100" value={Math.min(100, value)} />
      )}
    </div>
  )
}
interface MapDevice {
  name: string
  kind: string
  address?: string
  guestId?: number
  customKind?: boolean
  candidates?: unknown[]
  pve?: {
    interface?: { kind: string }
    node?: string
    origin?: string
    stale?: boolean
  }
}

type MapLink = import('@avel/ui').GraphEdge & {
  manual?: boolean
  hosting?: boolean
  network?: boolean
}

function MapPanel({ graph, current, select, editor }) {
  const surface = useRef(null)
  useEffect(() => {
    setView(null)
  }, [graph.nodes.length])
  const drag = useRef(null)
  const [size, resize] = useState({
    width: 0,
    height: 0,
  })
  const [view, setView] = useState(null)
  useEffect(() => {
    const observer = new ResizeObserver(([entry]) => {
      resize(entry.contentRect)
      setView(null)
    })
    observer.observe(surface.current)
    return () => observer.disconnect()
  }, [])
  const { width, height } = size
  const xs = graph.nodes.map((n) => n.position.x),
    ys = graph.nodes.map((n) => n.position.y)
  const left = Math.min(...xs),
    top = Math.min(...ys)
  const w = Math.max(...xs) - left + 186,
    h = Math.max(...ys) - top + 76
  const scale = Math.max(
    0.15,
    Math.min(1.12, (width - 56) / w, (height - 56) / h),
  )
  const fitted = useMemo(
    () => ({
      zoom: scale,
      x: (width - w * scale) / 2 - left * scale,
      y: (height - h * scale) / 2 - top * scale,
    }),
    [width, height, w, h, left, top, scale],
  )
  const viewport = view || fitted
  useEffect(() => {
    const element = surface.current
    const bounds = {
      width,
      height,
      left,
      top,
      w,
      h,
    }
    function wheel(event) {
      // Handle the gesture once, before GraphCanvas applies its own zoom.
      if (!event.cancelable || (!event.deltaX && !event.deltaY)) return
      event.preventDefault()
      event.stopPropagation()
      const rect = element.getBoundingClientRect()
      const unit =
        event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? height : 1
      const zoom = event.ctrlKey || event.metaKey
      const horizontal = !zoom && event.shiftKey && !event.deltaX
      const delta = {
        x: (horizontal ? event.deltaY : event.deltaX) * unit,
        y: horizontal ? 0 : event.deltaY * unit,
        zoom,
        anchorX: event.clientX - rect.left,
        anchorY: event.clientY - rect.top,
      }
      setView((previous) => scrollMap(previous || fitted, delta, bounds))
    }
    element.addEventListener('wheel', wheel, {
      capture: true,
      passive: false,
    })
    return () => element.removeEventListener('wheel', wheel, true)
  }, [width, height, left, top, w, h, fitted])
  function zoomBy(factor) {
    setView((previous) =>
      zoomAt(previous || fitted, factor, width / 2, height / 2),
    )
  }
  return (
    <section className="panel network-map">
      <div className="map-tools">
        <h2>{tr('Topology')}</h2>
        <span>
          {graph.nodes.length}{' '}
          {graph.nodes.length === 1 ? tr('node') : tr('nodes')} ·{' '}
          {graph.edges.length}{' '}
          {graph.edges.length === 1 ? tr('link') : tr('links')}
        </span>
        <div className="line">
          <Button
            size="sm"
            variant="ghost"
            aria-label={tr('Collapse')}
            onClick={() => zoomBy(1 / 1.2)}
          >
            <Minus />
          </Button>
          <output>{Math.round(viewport.zoom * 100)}%</output>
          <Button
            size="sm"
            variant="ghost"
            aria-label={tr('Enlarge')}
            onClick={() => zoomBy(1.2)}
          >
            <Plus />
          </Button>
          <Button
            size="sm"
            variant="secondary"
            aria-label={tr('Fits the view')}
            title={tr('Fits the view')}
            onClick={() => setView(null)}
          >
            <Scan />
          </Button>
        </div>
      </div>
      <div
        className={
          'map-surface' +
          (editor.editing ? ' map-editing' : '') +
          (crypto.randomUUID ? ' has-ports' : '')
        }
        ref={surface}
        onPointerDownCapture={(event) => {
          if (editor.editing) return
          // Let GraphCanvas handle background drags. On nodes and links, defer
          // selection to click so moving the map doesn't change the details.
          if (
            !event.isPrimary ||
            event.button !== 0 ||
            (event.target instanceof Element &&
              !event.target.closest(
                '.avel-graph-node-handle, .avel-graph-edge',
              ))
          )
            return
          event.preventDefault()
          event.stopPropagation()
          drag.current = {
            id: event.pointerId,
            x: event.clientX,
            y: event.clientY,
            viewport,
          }
        }}
        onPointerMoveCapture={(event) => {
          const start = drag.current
          if (!start || event.pointerId !== start.id || !(event.buttons & 1))
            return
          const dx = event.clientX - start.x,
            dy = event.clientY - start.y
          if (!start.moved) {
            if (Math.hypot(dx, dy) < 5) return
            event.currentTarget.setPointerCapture(start.id)
            start.moved = true
          }
          setView({
            ...start.viewport,
            x: start.viewport.x + dx,
            y: start.viewport.y + dy,
          })
        }}
        onPointerUpCapture={() => {
          drag.current = null
        }}
        onPointerCancelCapture={() => {
          drag.current = null
        }}
        onPointerLeave={() => {
          drag.current = null
        }}
      >
        <GraphCanvas<MapDevice>
          label={tr('Network Map')}
          gridSize={20}
          snapToGrid
          value={graph}
          readOnly={!editor.editing || editor.busy}
          isValidConnection={({ source, target }) =>
            !linked(graph.edges, source, target)
          }
          onValueChange={(next) => {
            if (!editor.editing || editor.busy) return
            setView(viewport)
            editor.change(graph, next)
          }}
          showOutline={false}
          viewport={viewport}
          minZoom={0.15}
          onViewportChange={setView}
          selection={{
            type: 'node',
            id: current.id,
          }}
          onSelectionChange={(s) => {
            if (s?.type === 'node') select(s.id)
            if (s?.type === 'edge') {
              const edge = graph.edges.find((e) => e.id === s.id)
              if (edge)
                select(current.id === edge.target ? edge.source : edge.target)
            }
          }}
          renderLink={(edge: MapLink, { midpoint, path }) =>
            edge.manual ||
            edge.hosting ||
            edge.network ||
            edge.source === current.id ||
            edge.target === current.id ? (
              <svg
                className={
                  'active-link' +
                  (edge.manual ? ' manual-link' : '') +
                  (edge.hosting ? ' hosting-link' : '') +
                  (edge.network ? ' pve-wire' : '') +
                  (edge.source === current.id || edge.target === current.id
                    ? ' selected'
                    : '')
                }
                width="2"
                height="2"
                aria-hidden="true"
              >
                <path
                  d={path}
                  transform={`translate(${1 - midpoint.x} ${1 - midpoint.y})`}
                  vectorEffect="non-scaling-stroke"
                />
              </svg>
            ) : null
          }
          renderNode={({ data: item }) => (
            <div className="network-node">
              <Device item={item} />
              <div>
                <strong>{item.name}</strong>
                {item.guestId ? (
                  <small className="guest-id">
                    {nodeLabels[item.kind]} {item.guestId}
                  </small>
                ) : (
                  item.customKind &&
                  item.address && <small>{nodeLabels[item.kind]}</small>
                )}
                {item.candidates && (
                  <small className="pve-ambiguous">
                    {tr('To be associated')}
                  </small>
                )}
                {item.pve && !item.address && (
                  <small>
                    {item.pve.interface
                      ? item.pve.interface.kind + ' · ' + item.pve.node
                      : item.pve.origin}
                    {item.pve.stale ? ' ' + tr('· Stale data') : ''}
                  </small>
                )}
                {(item.address || (!item.guestId && !item.pve)) && (
                  <code>
                    {item.address || nodeLabels[item.kind] || item.kind}
                  </code>
                )}
              </div>
            </div>
          )}
        />
      </div>
      <div className="map-bottom">
        <label htmlFor="host-picker">{tr('Selected node')}</label>
        <Picker
          id="host-picker"
          value={current.id}
          onValueChange={(id) => {
            select(id)
            setView(null)
          }}
          options={graph.nodes.map((n) => [n.id, n.label])}
        />
        <span className="map-hint">
          {tr('Scroll to move · Ctrl/⌘ + wheel to zoom')}
        </span>
      </div>
    </section>
  )
}
const storageKey = 'pilot.subnets.v1'
export function NetworkPage({
  tab: section,
  data,
  errors,
  initialHost,
  portHost,
  subnet,
  setSubnet,
}) {
  const [manual, setManual] = useState(
    () => JSON.parse(localStorage.getItem(storageKey)) || [],
  )
  const [id, select] = useState(initialHost)
  const editor = useTopology(data.topology, select)
  const networks = useMemo(
    () => pveNetworks(editor.map?.pve),
    [editor.map?.pve],
  )
  const full = useMemo(
    () => topology(data.network || [], data.docker, data.services),
    [data],
  )
  const filterKey = 'pilot.network.filters.v1'
  const [filters, setFilters] = useState(() => ({
    ...defaults,
    ...JSON.parse(localStorage.getItem(filterKey) || '{}'),
  }))
  const ports = useMemo(
    () => discoveredPorts(full, data.interfaces, filters),
    [full, data.interfaces, filters],
  )
  const views = useMemo(
    () => discoveredViews(ports, manual, filters),
    [full, data.interfaces, manual, ports, filters],
  )
  function apply(next) {
    localStorage.setItem(filterKey, JSON.stringify(next))
    setFilters(next)
    setSubnet('')
  }
  const tab =
    ['interfaces', 'traffic', 'ports'].includes(section) || section === 'router'
      ? section
      : 'map'
  const setTab = (next) => {
    location.hash = next === 'map' ? '/network' : '/network/' + next
  }
  const selectedView = views.find((v) => v.key === subnet)
  const infrastructure = tab === 'map' && subnet === 'infrastructure'
  const networkID =
    tab === 'map' && !infrastructure && !selectedView
      ? (networks.find((n) => n.id === subnet) || networks[0])?.id
      : undefined
  const active =
    selectedView ||
    (!infrastructure &&
    !networkID &&
    ['map', 'interfaces', 'traffic'].includes(tab)
      ? views[0]
      : undefined)
  const hostingMap = useMemo(
    () =>
      editor.map && {
        ...editor.map,
        pve: editor.map.pve?.filter((r) => !r.interface),
      },
    [editor.map],
  )
  const hosting = useMemo(
    () =>
      tab === 'map'
        ? overlay(
            withRouter(visibleTopology(full, views), data.gateway, views),
            hostingMap,
            undefined,
            full.nodes,
          )
        : null,
    [tab, full, views, data.gateway, hostingMap],
  )
  const graph = useMemo(() => {
    if (tab !== 'map') return filterGraph(full, active)
    if (networkID)
      return focusNetwork(
        overlay(full, editor.map, undefined, full.nodes),
        networkID,
        editor.map.positions,
      )
    if (!active) return hosting
    return overlay(
      withRouter(filterGraph(full, active), data.gateway, views, active),
      hostingMap,
      active,
      full.nodes,
    )
  }, [
    full,
    active,
    views,
    tab,
    data.gateway,
    editor.map,
    networkID,
    hosting,
    hostingMap,
  ])
  function choose(key) {
    const next = views.find((v) => v.key === key)
    const network = networks.find((n) => n.id === key)
    select(
      network?.id ||
        (next?.members.has(current?.id) || current?.data.manual
          ? current?.id
          : undefined),
    )
    setSubnet(key)
  }
  function update(view, entry) {
    const next = manual.filter((v) => v !== view?.manual)
    if (entry) {
      entry.key = view?.key || crypto.randomUUID()
      entry.source = view?.port ? 'agent' : 'manual'
      next.push(entry)
    }
    localStorage.setItem(storageKey, JSON.stringify(next))
    setManual(next)
    setSubnet(entry?.key || entry?.cidr || '')
  }
  const current =
    graph.nodes.find((n) => n.id === id) ||
    graph.nodes.find((n) => n.id === networkID) ||
    graph.nodes.find((n) => n.data.envs.length) ||
    graph.nodes[0]
  return (
    <>
      {tab !== 'router' &&
        Object.entries<string>(errors).map(([k, msg]) => (
          <Alert
            key={k}
            tone="warning"
            title={
              {
                topology: tr('Manual devicees not available'),
                network: tr('Topology not available'),
                gateway: tr('Router not available'),
                interfaces: tr('Agent interfaces not available'),
                docker: tr('Docker not available'),
                services: tr('Services not available'),
              }[k]
            }
          >
            {msg}
          </Alert>
        ))}
      <Tabs
        value={tab}
        select={setTab}
        items={{
          map: tr('Topology'),
          interfaces: tr('Interfaces'),
          traffic: tr('Traffic'),
          ports: tr('Ports'),
          router: 'Router',
        }}
      />
      {tab !== 'ports' && tab !== 'router' && (
        <NetworkFilter
          views={views}
          active={active}
          nodes={full.nodes}
          devices={tab === 'map' ? editor.map?.devices : undefined}
          networks={tab === 'map' ? networks : []}
          networkID={networkID}
          infrastructureCount={hosting?.nodes.length}
          choose={choose}
          update={update}
          onEditTopology={
            tab === 'map' && editor.map?.editable && !editor.editing
              ? editor.begin
              : undefined
          }
          filters={
            <DiscoveryFilter ports={ports} filters={filters} apply={apply} />
          }
        />
      )}
      {tab === 'map' &&
        !active &&
        editor.map?.pve?.some((r) => r.network_partial) && (
          <Alert tone="warning">
            {tr(
              'Partial PVE Networks. Check the reading permissions on the nodes and guests.',
            )}
          </Alert>
        )}
      {tab === 'map' &&
        !!editor.map?.pve?.length &&
        editor.map.pve.every((r) => !r.vmid) && (
          <Alert tone="warning">
            {tr(
              'No VMs or LXC in the PVE inventory of the map. If you expect guests, check token permissions and',
            )}{' '}
            <a href="#/pve">{tr('Synchronize Proxmox VE')}</a>.
          </Alert>
        )}
      {tab === 'map' && (
        <TopologyEditor
          editor={editor}
          networkID={networkID}
          graph={graph}
          current={current}
          views={views}
          active={active}
        />
      )}
      {tab === 'ports' ? (
        <NetworkPorts
          nodes={full.nodes}
          data={data}
          portHost={portHost}
          initialHost={initialHost}
        />
      ) : tab === 'router' ? (
        <RouterStatus nodes={full.nodes} />
      ) : tab !== 'map' ? (
        <NetworkTools
          key={active?.key}
          tab={tab}
          view={active}
          nodes={full.nodes}
          data={data}
        />
      ) : current ? (
        <div className="network-layout">
          <MapPanel
            key={active?.key || networkID || 'infrastructure'}
            editor={editor}
            graph={graph}
            current={current}
            select={select}
          />
          <Details
            editor={editor}
            item={current.data}
            views={views.filter((v) => v.members.has(current.id))}
            active={active}
            choose={choose}
            select={select}
            unavailable={!!errors.services}
          />
        </div>
      ) : (
        <EmptyState
          title={
            active ? tr('No nodes in this network') : tr('No node available')
          }
          description={
            active ? tr('You can add addresses with Edit Network.') : undefined
          }
        />
      )}
    </>
  )
}
