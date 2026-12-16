import { Picker } from './Picker'
import React, { useState, useMemo, useRef, useEffect } from 'react'
import { Alert, Badge, Button, EmptyState, GraphCanvas } from '@avel/ui'
import {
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
import { demo } from './api'
import { NetworkTools, Tabs } from './NetworkTools'
import { ServerNetworks } from './DockerControls'
import { SharedNetworks } from './Management'
import { NetworkFilter } from './NetworkFilter'
import { networkViews, filterGraph } from './subnets'
import {
  defaults,
  discoveredPorts,
  discoveredViews,
  visibleTopology,
} from './discovery'
import { DiscoveryFilter } from './DiscoveryFilter'
import { topology } from './network'
import { bytes, percent } from './dockerData'
import { Artwork } from './Artwork'
import './network.css'

const kinds = {
  host: 'Host',
  vm: 'Macchina virtuale',
  router: 'Router',
  switch: 'Switch',
  nas: 'NAS',
  internet: 'Internet',
}
function Device({ item }) {
  const Icon = item.envs.length
    ? Container
    : {
        router: Router,
        switch: Network,
        nas: HardDrive,
        vm: Monitor,
        internet: Globe,
      }[item.kind] || Server
  return (
    <span className={'device ' + item.kind}>
      <Icon />
    </span>
  )
}

function Details({ item, select, unavailable, views, active, choose }) {
  return (
    <aside className="panel host-info" aria-label="Dettaglio host">
      <div className="host-heading">
        {item.envs.length === 1 && (
          <Artwork
            kind="docker"
            id="network-host"
            containerCount={item.envs[0].stats?.num_containers}
          />
        )}
        <small>
          {item.envs.length ? 'Host Docker' : kinds[item.kind] || item.kind}
        </small>
        <h2>{item.name}</h2>
        {!demo && (
          <p>
            {!item.online
              ? 'Agent offline'
              : item.fresh
                ? 'Agent attivo'
                : 'In attesa di dati recenti'}
            {item.collected_at &&
              ' · ' + new Date(item.collected_at).toLocaleString('it-IT')}
          </p>
        )}
        <code>{item.address || 'Indirizzo non disponibile'}</code>
        <a className="host-link" href={'#/network/host/' + item.id}>
          Dettaglio host <ChevronRight />
        </a>
      </div>
      {item.notes && <p>{item.notes}</p>}
      {views.length > 0 && (
        <section>
          <h3>Reti dell’host · {views.length}</h3>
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
                      ? 'Interfaccia attiva'
                      : 'Interfaccia inattiva'}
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
                  {v.name} · Rotte {v.family === 'ipv4' ? 'IPv4' : 'IPv6'} (
                  {v.routes.length})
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
                  <span>Container</span>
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
              <p>{stats?.message || 'Metriche non disponibili'}</p>
            )}
          </section>
        )
      })}
      <section>
        <h3>Collegamenti · {item.neighbors.size}</h3>
        {[...item.neighbors].map((n) => (
          <button className="neighbor" key={n.id} onClick={() => select(n.id)}>
            <Device item={n} />
            {n.name}
            <ChevronRight />
          </button>
        ))}
        {!item.neighbors.size && <p>Nessun collegamento registrato</p>}
      </section>
      <section>
        <h3>Servizi {unavailable ? '' : '· ' + item.services.length}</h3>
        {unavailable ? (
          <p>Elenco non disponibile</p>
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
          <p>Nessun servizio associato</p>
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

function MapPanel({ graph, current, select }) {
  const surface = useRef(null)
  const drag = useRef(null)
  const [size, resize] = useState({ width: 0, height: 0 })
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
    const bounds = { width, height, left, top, w, h }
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
    element.addEventListener('wheel', wheel, { capture: true, passive: false })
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
        <h2>Topologia</h2>
        <span>
          {graph.nodes.length} nodi · {graph.edges.length} collegamenti
        </span>
        <div className="line">
          <Button
            size="sm"
            variant="ghost"
            aria-label="Riduci"
            onClick={() => zoomBy(1 / 1.2)}
          >
            <Minus />
          </Button>
          <output>{Math.round(viewport.zoom * 100)}%</output>
          <Button
            size="sm"
            variant="ghost"
            aria-label="Ingrandisci"
            onClick={() => zoomBy(1.2)}
          >
            <Plus />
          </Button>
          <Button
            size="sm"
            variant="secondary"
            aria-label="Adatta alla vista"
            title="Adatta alla vista"
            onClick={() => setView(null)}
          >
            <Scan />
          </Button>
        </div>
      </div>
      <div
        className="map-surface"
        ref={surface}
        onPointerDownCapture={(event) => {
          // Let GraphCanvas handle background drags. On nodes and links, defer
          // selection to click so moving the map doesn't change the details.
          if (
            !event.isPrimary ||
            event.button !== 0 ||
            !event.target.closest('.avel-graph-node-handle, .avel-graph-edge')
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
        <GraphCanvas
          label="Mappa di rete"
          value={graph}
          readOnly
          showOutline={false}
          viewport={viewport}
          minZoom={0.15}
          onViewportChange={setView}
          selection={{ type: 'node', id: current.id }}
          onSelectionChange={(s) => {
            if (s?.type === 'node') select(s.id)
            if (s?.type === 'edge') {
              const edge = graph.edges.find((e) => e.id === s.id)
              if (edge)
                select(current.id === edge.target ? edge.source : edge.target)
            }
          }}
          renderLink={(edge, { midpoint, path }) =>
            edge.source === current.id || edge.target === current.id ? (
              <svg
                className="active-link"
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
                <code>{item.address || kinds[item.kind] || item.kind}</code>
              </div>
            </div>
          )}
        />
      </div>
      <div className="map-bottom">
        <label htmlFor="host-picker">Nodo selezionato</label>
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
          Scorri per spostarti · Ctrl/⌘ + rotella per lo zoom
        </span>
      </div>
    </section>
  )
}
const demoNames = {
  '10.0.5.0/24': 'LAN',
  '10.0.20.0/24': 'Storage',
  '10.0.30.0/24': 'Gestione',
}
const storageKey = demo ? 'pilot.demo.subnets.v1' : 'pilot.subnets.v1'
export function NetworkPage({
  tab: section,
  data,
  errors,
  initialHost,
  subnet,
  setSubnet,
}) {
  const [manual, setManual] = useState(
    () => JSON.parse(localStorage.getItem(storageKey)) || [],
  )
  const [id, select] = useState(initialHost)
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
    () =>
      demo
        ? networkViews(full, data.interfaces, manual).map((v) => ({
            ...v,
            key: v.cidr,
            name: (!v.manual && demoNames[v.cidr]) || v.name,
          }))
        : discoveredViews(ports, manual, filters),
    [full, data.interfaces, manual, ports, filters],
  )
  function apply(next) {
    localStorage.setItem(filterKey, JSON.stringify(next))
    setFilters(next)
    setSubnet('')
  }
  const tab =
    ['interfaces', 'traffic'].includes(section) || section === 'shared'
      ? section
      : 'map'
  const setTab = (next) => {
    location.hash = next === 'map' ? '/network' : '/network/' + next
  }
  const active =
    views.find((v) => v.key === subnet) ||
    (['interfaces', 'traffic'].includes(tab) ? views[0] : undefined)
  function changeTab(next) {
    if (!active && !['map', 'shared'].includes(next) && views.length)
      setSubnet(views[0].key)
    setTab(next)
  }
  const graph = useMemo(
    () =>
      active || demo ? filterGraph(full, active) : visibleTopology(full, views),
    [full, active, views],
  )
  function choose(cidr) {
    if (!cidr) setTab('map')
    const next = views.find((v) => v.key === cidr)
    if (current && (!next || next.members.has(current.id))) select(current.id)
    else select(undefined)
    setSubnet(cidr)
  }
  function update(view, entry) {
    if (demo && !view && views.some((v) => v.cidr === entry.cidr))
      throw Error('Rete già presente. Selezionala e usa Personalizza rete.')
    const next = manual.filter((v) => v !== view?.manual)
    if (entry) {
      if (!demo) {
        entry.key = view?.key || crypto.randomUUID()
        entry.source = view?.port ? 'agent' : 'manual'
      }
      next.push(entry)
    }
    localStorage.setItem(storageKey, JSON.stringify(next))
    setManual(next)
    setSubnet(entry?.key || entry?.cidr || '')
  }
  const current =
    graph.nodes.find((n) => n.id === id) ||
    graph.nodes.find((n) => n.data.envs.length) ||
    graph.nodes[0]
  return (
    <>
      {Object.entries(errors).map(([k, msg]) => (
        <Alert
          key={k}
          tone="warning"
          title={
            {
              network: 'Topologia non disponibile',
              interfaces: 'Interfacce degli agent non disponibili',
              docker: 'Docker non disponibile',
              services: 'Servizi non disponibili',
            }[k]
          }
        >
          {msg}
        </Alert>
      ))}
      <Tabs
        value={tab}
        select={changeTab}
        items={{
          map: 'Topologia',
          interfaces: 'Interfacce',
          traffic: 'Traffico',
          shared: 'Reti condivise',
        }}
      />
      {tab !== 'shared' && (
        <NetworkFilter
          views={views}
          active={active}
          nodes={full.nodes}
          choose={choose}
          update={update}
          filters={
            !demo && (
              <DiscoveryFilter ports={ports} filters={filters} apply={apply} />
            )
          }
        />
      )}
      {tab === 'shared' ? (
        data.docker ? (
          demo ? (
            <SharedNetworks hosts={data.docker} />
          ) : (
            <ServerNetworks hosts={data.docker} samples={data.interfaces} />
          )
        ) : (
          !errors.docker && <p>Caricamento…</p>
        )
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
            key={active?.key || 'all'}
            graph={graph}
            current={current}
            select={select}
          />
          <Details
            item={current.data}
            views={views.filter((v) => v.members.has(current.id))}
            active={active}
            choose={choose}
            select={select}
            unavailable={!demo || !!errors.services}
          />
        </div>
      ) : (
        <EmptyState
          title={
            active ? 'Nessun host in questa rete' : 'Nessun host disponibile'
          }
          description={
            active
              ? 'Puoi aggiungere indirizzi con Personalizza rete.'
              : undefined
          }
        />
      )}
    </>
  )
}
