import { Setup } from './Setup'
import { Picker } from './Picker'
import React, { useState, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { Button, Badge, Input, EmptyState, Alert } from '@avel/ui'
import {
  GitCompareArrows,
  RefreshCw,
  Plus,
  ChevronLeft,
  ChevronRight,
  ArrowDownUp,
  Search,
  Globe,
  Network,
  ShieldCheck,
  Link2,
  Pin,
  ExternalLink,
  Cloud,
  Server,
  Ellipsis,
  ArrowUp,
  ArrowDown,
} from 'lucide-react'
import '@avel/ui/styles.css'
import './styles.css'
import { origins, certificates } from './resources'
import { Operations } from './Operations'
import { Catalog, Reconciliation } from './Catalog'
import { ServerHome } from './ServerHome'
import { ServerDeployment } from './ServerProjects'
import { demo, list, endSession, readSetup } from './api'
import { ResourceDialog, Login, labels, provider } from './Dialogs'
import { Docker, dockerCell } from './Docker'
import { Overview, Status } from './Overview'
import { serviceState } from './operations'
import { HostPage } from './HostPage'
import { Fleet } from './Fleet'
import { Header } from './Header'
import { Monitoring } from './Monitoring'
import './p1.css'
import { NetworkPage } from './Network'
import { Deployment, ProxyRules } from './Management'
import { Tabs } from './NetworkTools'
import { Artwork } from './Artwork'
const categories = {
  ...(!demo
    ? {
        locations: 'Percorsi',
        redirects: 'Redirect',
        streams: 'Stream TCP/UDP',
      }
    : {}),
  records: 'Record DNS',
  routes: 'Record proxy',
  certs: 'Certificati',
}
const pages = {
  dashboard: 'Panoramica',
  ...(!demo ? { providers: 'Provider', settings: 'Impostazioni' } : {}),
  resources: 'Risorse',
  services: 'Servizi',
  docker: 'Docker',
  network: 'Rete',
  monitor: 'Monitoraggio',
  logs: 'Log',
  updates: 'Aggiornamenti',
  reconcile: 'Riconciliazione',
  deployment: 'Deployment',
  ...(!demo ? { operations: 'Piani e job' } : {}),
}
const icons = {
  records: Globe,
  routes: Network,
  certs: ShieldCheck,
  managed: Link2,
  external: ExternalLink,
  static: Pin,
}
const columns = {
  locations: {
    domain: 'Dominio',
    path: 'Percorso',
    upstream: 'Destinazione',
    tls: 'TLS',
    websocket: 'WebSocket',
    custom: 'Direttive personalizzate',
    type: 'Gestione',
  },
  redirects: {
    domain: 'Dominio',
    code: 'HTTP',
    upstream: 'Destinazione',
    preserve: 'Percorso e query',
    type: 'Gestione',
  },
  streams: {
    protocol: 'Protocollo',
    listen: 'Ascolto NPM',
    upstream: 'Destinazione',
    type: 'Gestione',
  },
  records: {
    name: 'Nome',
    record_type: 'Tipo',
    value: 'Valore',
    ttl: 'TTL',
    type: 'Gestione',
  },
  routes: {
    domain: 'Dominio',
    upstream: 'Destinazione',
    tls: 'TLS',
    websocket: 'WebSocket',
    type: 'Gestione',
  },
  certs: {
    domain: 'Dominio',
    expires_at: 'Scadenza',
    validity: 'Validità',
    type: 'Gestione',
  },
  services: {
    name: 'Servizio',
    domain: 'Dominio',
    upstream: 'Destinazione',
    status: 'Stato',
  },
  docker: {
    name: 'Container',
    stack: 'Stack',
    published: 'Porte pubblicate',
    cpu: 'CPU',
    ram: 'RAM',
    state: 'Stato',
  },
}
function cell(k, r) {
  if (k === 'status') return <Status value={serviceState(r)} />
  const v = r[k]
  if (k === 'type') {
    const Icon = icons[v]
    return (
      <Badge className={'origin ' + v}>
        <Icon />
        {labels[v]}
      </Badge>
    )
  }
  if (k === 'preserve' || k === 'custom') return v ? 'Sì' : 'No'
  if (k === 'record_type') return <span className={'code ' + v}>{v}</span>
  if (k === 'ttl') return v === 1 ? 'Auto' : v + ' s'
  if (
    ['expires_at', 'validity'].includes(k) &&
    !Number.isFinite(Date.parse(r.expires_at))
  )
    return 'Sconosciuta'
  if (k === 'expires_at')
    return new Date(v).toLocaleDateString('it', {
      day: 'numeric',
      month: 'short',
      year: 'numeric',
    })
  if (k === 'validity') {
    const days = Math.ceil((Date.parse(r.expires_at) - Date.now()) / 86400000)
    return (
      <Badge tone={days <= 0 ? 'danger' : days <= 30 ? 'warning' : 'success'}>
        {days <= 0 ? 'Scaduto' : days + ' giorni'}
      </Badge>
    )
  }
  if (typeof v === 'boolean') return v ? 'Sì' : 'No'
  return v
}
function Inventory({ kind, rows, open, title, onPort, initialQuery = '' }) {
  const render = kind === 'docker' ? (k, r) => dockerCell(k, r, onPort) : cell
  const [query, search] = useState(initialQuery),
    [origin, filter] = useState(''),
    [page, move] = useState(0),
    [sort, order] = useState({})
  const filtered = rows.filter(
    (r) =>
      (!origin || origin === r.type) &&
      Object.keys(columns[kind]).some((k) =>
        String(k === 'status' ? serviceState(r)[0] : (r[k] ?? ''))
          .toLowerCase()
          .includes(query.trim().toLowerCase()),
      ),
  )
  if (sort.key)
    filtered.sort(
      (a, b) =>
        (['cpu', 'ram'].includes(sort.key)
          ? (a[sort.key] ?? -1) - (b[sort.key] ?? -1)
          : String(
              sort.key === 'status' ? serviceState(a)[0] : a[sort.key],
            ).localeCompare(
              String(sort.key === 'status' ? serviceState(b)[0] : b[sort.key]),
              'it',
              {
                numeric: true,
              },
            )) * sort.dir,
    )
  const size = 10,
    total = filtered.length,
    last = Math.max(0, Math.ceil(total / size) - 1),
    current = Math.min(last, page),
    start = current * size
  const Provider = kind === 'records' ? Cloud : Server
  return (
    <section className="panel">
      <div className="toolbar">
        <div className="line">
          <h2>{title || categories[kind] || pages[kind]}</h2>
          {provider[kind] && (
            <span className={'provider ' + kind}>
              <Provider />
              {provider[kind]}
            </span>
          )}
        </div>
        <div className="tools">
          <div className="search">
            <Search />
            <Input
              type="search"
              aria-label="Cerca"
              placeholder={
                kind === 'docker' ? 'Cerca container…' : 'Cerca risorsa…'
              }
              value={query}
              onValueChange={(v) => {
                search(v)
                move(0)
              }}
            />
          </div>
          {categories[kind] && (
            <div className="filter">
              <Picker
                aria-label="Gestione"
                value={origin}
                onValueChange={(v) => {
                  filter(v)
                  move(0)
                }}
                options={[
                  ['', 'Tutte le gestioni'],
                  ...Object.entries(origins),
                ]}
              />
            </div>
          )}
        </div>
      </div>
      <div className="scroll">
        <table className={kind === 'docker' ? 'docker' : undefined}>
          <thead>
            <tr>
              {Object.entries(columns[kind]).map(([k, label]) => {
                const key = k === 'validity' ? 'expires_at' : k,
                  Icon =
                    sort.key !== key
                      ? ArrowDownUp
                      : sort.dir === 1
                        ? ArrowUp
                        : ArrowDown
                return (
                  <th key={k}>
                    <button
                      onClick={() => {
                        order({ key, dir: sort.key === key ? -sort.dir : 1 })
                        move(0)
                      }}
                    >
                      {label}
                      <Icon />
                    </button>
                  </th>
                )
              })}
              <th aria-label="Azioni" />
            </tr>
          </thead>
          <tbody>
            {filtered.slice(start, start + size).map((r, i) => (
              <tr key={i} onClick={() => open(r)}>
                {Object.keys(columns[kind]).map((k, j) => (
                  <td key={k}>
                    {j === 0 ? (
                      <button className="name">
                        {render(k, r)}
                        {r.enabled === false
                          ? ' · Disabilitata'
                          : r.pending
                            ? ' · In attesa'
                            : ''}
                      </button>
                    ) : (
                      render(k, r)
                    )}
                  </td>
                ))}
                <td>
                  <Button
                    size="sm"
                    variant="ghost"
                    aria-label={'Dettagli ' + (r.name || r.domain)}
                  >
                    <Ellipsis />
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!total && (
        <EmptyState
          title={kind === 'docker' ? 'Nessun container' : 'Nessuna risorsa'}
          description={
            rows.length
              ? 'Prova a cambiare ricerca o filtro.'
              : 'Non ci sono ancora elementi in questa sezione.'
          }
        />
      )}
      <div className="pagination">
        <span>
          {total ? start + 1 : 0}–{Math.min(start + size, total)} di {total}
        </span>
        <div className="line">
          <Button
            variant="secondary"
            size="sm"
            aria-label="Precedente"
            disabled={!current}
            onClick={() => move(current - 1)}
          >
            <ChevronLeft />
          </Button>
          {current + 1} / {last + 1}
          <Button
            variant="secondary"
            size="sm"
            aria-label="Successiva"
            disabled={current === last}
            onClick={() => move(current + 1)}
          >
            <ChevronRight />
          </Button>
        </div>
      </div>
    </section>
  )
}
function route() {
  const legacy = {
    '#/manage': '#/deployment/projects',
    '#/manage/git': '#/deployment/projects',
    '#/manage/secrets': '#/deployment/secrets',
    '#/manage/networks': '#/network/shared',
    '#/manage/proxy': '#/resources/routes/advanced',
  }
  const [original, params] = location.hash.split('?')
  const path =
    demo && Object.hasOwn(legacy, original) ? legacy[original] : original
  if (path !== original)
    history.replaceState(null, '', path + (params ? '?' + params : ''))
  const [, section, detail, id, container] = path.split('/')
  const page = Object.hasOwn(pages, section) ? section : 'dashboard'
  return {
    page,
    tab: page === 'resources' ? id : detail,
    planId: page === 'operations' ? id : null,
    logKey:
      !demo &&
      page === 'logs' &&
      /^\d+$/.test(detail) &&
      /^(host|[a-f0-9]{64})$/.test(id)
        ? detail + ':' + id
        : '',
    deploymentPath:
      page === 'deployment' ? { projectId: id, section: container } : null,
    resourceQuery:
      page === 'resources' ? new URLSearchParams(params).get('q') || '' : '',
    serviceId:
      ['services', 'reconcile'].includes(page) && /^\d+$/.test(detail)
        ? detail
        : null,
    resource:
      page === 'resources' && Object.hasOwn(categories, detail)
        ? detail
        : 'records',
    stacks:
      page === 'docker' && detail === 'stacks' && /^\d+$/.test(id)
        ? { host: id, name: container }
        : null,
    container:
      page === 'docker' &&
      detail === 'container' &&
      /^[0-9]+$/.test(id) &&
      /^[a-zA-Z0-9_-]+$/.test(container || '')
        ? { host: id, id: container }
        : null,
    consoleView: detail === 'host' && container === 'console',
    hostId:
      detail === 'host' &&
      ['network', 'docker'].includes(page) &&
      /^(docker-)?[0-9]+$/.test(id)
        ? id
        : null,
  }
}
function App() {
  const [dark, theme] = useState(localStorage.getItem('pilot.theme') === 'dark')
  const [auth, authorize] = useState(
    demo || !!sessionStorage.getItem('pilot.session'),
  )
  const [
    {
      page,
      tab,
      planId,
      logKey,
      deploymentPath,
      hostId,
      consoleView,
      container,
      serviceId,
      resource: category,
      resourceQuery,
      stacks,
    },
    setRoute,
  ] = useState(route)
  const overviewPage =
    page === 'dashboard' || page === 'reconcile' || !!serviceId
  const [selectedHost, rememberHost] = useState(() =>
    hostId || container ? { [page]: hostId || container.host } : {},
  )
  useEffect(() => {
    function changed() {
      const next = route()
      if (next.hostId || next.container)
        rememberHost((old) => ({
          ...old,
          [next.page]: next.hostId || next.container.host,
        }))
      setRoute(next)
      open(undefined)
      window.scrollTo(0, 0)
    }
    window.addEventListener('hashchange', changed)
    return () => window.removeEventListener('hashchange', changed)
  }, [])
  function navigate(key) {
    location.hash = '/' + key
  }
  const [setup, setSetup] = useState(null)
  const [setupError, setupFail] = useState('')
  useEffect(() => {
    if (demo) return
    let live = true
    setSetup(null)
    setupFail('')
    readSetup(auth).then(
      (data) => {
        if (live) setSetup(data)
      },
      (error) => {
        if (live) setupFail(error.message)
      },
    )
    return () => {
      live = false
    }
  }, [auth])
  const [proposal, setProposal] = useState(null)
  function inspectProposal(draft) {
    setProposal(draft)
    navigate('resources/routes/advanced')
  }
  useEffect(() => {
    if (page !== 'resources' || category !== 'routes' || tab !== 'advanced')
      setProposal(null)
  }, [page, category, tab])
  const [subnet, setSubnet] = useState('')
  function choose(key) {
    location.hash = '/resources/' + key
  }
  const [data, setData] = useState({}),
    [errors, setErrors] = useState({}),
    [loading, load] = useState(false),
    [version, reload] = useState(0)
  const [dialog, open] = useState(undefined)
  const realInventory = !demo && ['docker', 'network'].includes(page)
  const resources = page === 'resources',
    kind = resources ? category : page
  const advanced = demo && kind === 'routes' && tab === 'advanced'
  function logout() {
    setSetup(null)
    if (!demo) endSession().catch(() => {})
    authorize(false)
    open(undefined)
    setData({})
    setErrors({})
  }
  useEffect(() => {
    window.addEventListener('expired', logout)
    return () => window.removeEventListener('expired', logout)
  }, [])
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light'
    localStorage.setItem('pilot.theme', dark ? 'dark' : 'light')
  }, [dark])
  useEffect(() => {
    if (
      (!demo && !realInventory) ||
      !auth ||
      overviewPage ||
      ['monitor', 'logs', 'updates', 'deployment'].includes(page)
    )
      return
    let active = true
    load(true)
    const keys = realInventory
      ? page === 'network'
        ? ['network', 'interfaces', 'docker', 'services']
        : hostId
          ? ['network', 'docker', 'services']
          : ['docker', 'services']
      : resources
        ? [...Object.keys(categories), ...(demo ? ['docker'] : [])]
        : page === 'network' && !hostId
          ? ['network', 'docker', 'services', 'interfaces']
          : hostId
            ? ['network', 'docker', 'services']
            : page === 'docker'
              ? ['docker', 'services']
              : [page]
    Promise.allSettled(keys.map(list)).then((results) => {
      if (!active) return
      const next = {},
        fail = {}
      results.forEach((v, i) => {
        if (v.status === 'fulfilled') next[keys[i]] = v.value
        else fail[keys[i]] = v.reason.message
      })
      if (next.certs) next.certs = certificates(next.certs, next.routes || [])
      setData(next)
      setErrors(fail)
      load(false)
    })
    return () => {
      active = false
    }
  }, [page, hostId, version, auth, overviewPage])
  useEffect(() => {
    if (!realInventory || !auth) return
    const timer = setInterval(() => {
      if (!document.hidden) reload((v) => v + 1)
    }, 15000)
    return () => clearInterval(timer)
  }, [realInventory, auth])
  function refresh() {
    reload((v) => v + 1)
  }
  const configuring = !demo && (setup?.initial || (auth && setup?.step < 7))
  return (
    <>
      <Header
        auth={auth && !configuring && (demo || !!setup)}
        page={page}
        category={category}
        tab={tab}
        dark={dark}
        toggleTheme={() => theme(!dark)}
        logout={logout}
        inspect={inspectProposal}
      />
      {!demo && !setup ? (
        <main className="wrap">
          {setupError ? (
            <>
              <Alert tone="danger">{setupError}</Alert>
              <Button onClick={() => location.reload()}>Riprova</Button>
            </>
          ) : (
            'Caricamento…'
          )}
        </main>
      ) : configuring || (!demo && auth && page === 'settings') ? (
        <Setup
          state={setup}
          update={setSetup}
          logout={logout}
          onLogin={() => {
            setSetup(null)
            authorize(true)
          }}
        />
      ) : !auth ? (
        <Login
          mfa={setup?.mfa}
          onLogin={() => {
            setSetup(null)
            authorize(true)
          }}
        />
      ) : !demo && page === 'deployment' ? (
        <ServerDeployment tab={tab} {...deploymentPath} />
      ) : !demo && page === 'reconcile' ? (
        <Reconciliation />
      ) : !demo && page === 'operations' ? (
        <Operations key={planId || tab} initialHost={tab} planId={planId} />
      ) : !demo &&
        ['dashboard', 'services', 'resources', 'providers'].includes(page) ? (
        <Catalog
          agentAddress={setup?.settings?.address}
          key={[page, category, serviceId, resourceQuery].join('/')}
          page={page}
          kind={category}
          id={serviceId}
          query={resourceQuery}
          Inventory={Inventory}
        />
      ) : !demo &&
        !realInventory &&
        !['logs', 'updates', 'monitor'].includes(page) ? (
        <ServerHome address={setup?.settings?.address} />
      ) : (
        <main className="wrap">
          {page === 'deployment' ? (
            <Deployment tab={tab} {...deploymentPath} />
          ) : page === 'updates' || page === 'logs' ? (
            <Fleet key={page + logKey} page={page} logKey={logKey} />
          ) : page === 'monitor' ? (
            <Monitoring />
          ) : overviewPage ? (
            <Overview key={page + serviceId} page={page} id={serviceId} />
          ) : hostId ? (
            <HostPage
              key={page + hostId}
              source={page}
              consoleView={consoleView}
              id={hostId}
              data={data}
              errors={errors}
              back={() => navigate(page)}
              refresh={refresh}
              version={version}
              loading={loading}
            />
          ) : (
            <>
              <div
                className="heading"
                style={container ? { display: 'none' } : undefined}
              >
                <div>
                  <h1>{pages[page]}</h1>
                  <p>
                    {resources
                      ? demo
                        ? 'Gestisci DNS, proxy, stream e certificati TLS.'
                        : 'Gestisci i record DNS, i record proxy e i certificati TLS.'
                      : page === 'docker'
                        ? demo
                          ? 'Seleziona un host per gestire container e stack Compose.'
                          : 'Prepara e conferma operazioni su container e stack Compose.'
                        : page === 'network'
                          ? tab === 'shared'
                            ? 'Gestisci le porte e le dipendenze dei container che condividono la rete.'
                            : demo
                              ? 'Scegli una rete e seleziona un host per vedere collegamenti e servizi.'
                              : 'Seleziona una rete per consultare interfacce e traffico degli host.'
                          : 'Servizi esposti tramite Pilot.'}
                  </p>
                </div>
                <div className="actions">
                  <Button
                    variant="secondary"
                    disabled={loading}
                    onClick={refresh}
                  >
                    <RefreshCw className={loading ? 'spin' : ''} />
                    Aggiorna
                  </Button>
                  {resources && !advanced && (
                    <Button onClick={() => open(null)}>
                      <Plus />
                      {kind === 'certs' ? 'Nuovo proxy TLS' : 'Nuovo record'}
                    </Button>
                  )}
                </div>
              </div>
              {page === 'docker' && !container && (
                <a href="#/network/shared" className="host-link audit-link">
                  <Network />
                  Reti condivise
                </a>
              )}
              {resources && (
                <a className="host-link audit-link" href="#/reconcile">
                  <GitCompareArrows />
                  Verifica differenze
                </a>
              )}
              {resources && (
                <div className="cards">
                  {Object.entries(categories).map(([key, title]) => {
                    const Icon = icons[key]
                    return (
                      <button
                        key={key}
                        className={'panel ' + key}
                        aria-pressed={kind === key}
                        onClick={() => choose(key)}
                      >
                        <Artwork kind={key} />
                        <span>
                          <Icon />
                          {demo && key === 'routes' ? 'Proxy e stream' : title}
                        </span>
                        <strong>{data[key]?.length ?? '–'}</strong>
                      </button>
                    )
                  })}
                </div>
              )}
              {demo && kind === 'routes' && (
                <Tabs
                  items={{
                    routes: 'Record proxy',
                    'routes/advanced': 'Regole avanzate e stream',
                  }}
                  value={advanced ? 'routes/advanced' : 'routes'}
                  select={choose}
                />
              )}
              {kind === 'certs' && errors.routes && (
                <Alert tone="warning">
                  Proxy non disponibili. La classificazione dei certificati
                  statici potrebbe essere incompleta.
                </Alert>
              )}
              {advanced ? (
                errors.docker ? (
                  <Alert tone="danger">{errors.docker}</Alert>
                ) : data.docker ? (
                  <ProxyRules
                    key={proposal?.id}
                    hosts={data.docker}
                    draft={proposal}
                  />
                ) : (
                  <p>Caricamento…</p>
                )
              ) : page === 'network' &&
                (data.network || data.docker || data.interfaces) ? (
                <NetworkPage
                  tab={tab}
                  key={page}
                  initialHost={selectedHost.network}
                  subnet={subnet}
                  setSubnet={setSubnet}
                  data={data}
                  errors={errors}
                />
              ) : errors[kind] ? (
                <Alert tone="danger" title="Impossibile caricare le risorse">
                  {errors[kind]}
                </Alert>
              ) : page === 'docker' && data.docker ? (
                <Docker
                  initialHost={selectedHost.docker}
                  stacks={stacks}
                  detail={container}
                  loading={loading}
                  hosts={data.docker}
                  services={data.services}
                  refresh={refresh}
                  Inventory={Inventory}
                  open={(s) => navigate('services/' + s.id)}
                />
              ) : data[kind] ? (
                <Inventory
                  key={kind + resourceQuery}
                  initialQuery={resourceQuery}
                  kind={kind}
                  rows={data[kind]}
                  open={
                    kind === 'services'
                      ? (s) => navigate('services/' + s.id)
                      : open
                  }
                />
              ) : (
                <p>Caricamento…</p>
              )}
              {dialog !== undefined && (
                <ResourceDialog
                  kind={!dialog && kind === 'certs' ? 'routes' : kind}
                  row={dialog}
                  close={() => open(undefined)}
                  refresh={refresh}
                />
              )}
            </>
          )}
        </main>
      )}
    </>
  )
}
createRoot(document.getElementById('root')).render(<App />)
