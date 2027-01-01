import { providerNames } from './providers.ts'
import type { Inventory } from './inventory'
import { tr, locale, uiMessages } from './i18n.ts'
import { PVE } from './PVE'
import { Setup } from './Setup'
import { Picker } from './Picker'
import React, { useState, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import {
  Button,
  Badge,
  Input,
  EmptyState,
  Alert,
  ThemeProvider,
} from '@avel/ui'
import {
  RefreshCw,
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
import { origins, proxyTabs, resourceGroup } from './resources'
import { Operations } from './Operations'
import { Catalog, Reconciliation } from './Catalog'
import { ServerHome } from './ServerHome'
import { ServerDeployment } from './ServerProjects'
import { list, endSession, readSetup } from './api'
import { Login, labels, provider } from './Dialogs'
import { Volumes } from './Volumes'
import { ServerNetworks } from './DockerControls'
import { Docker, dockerCell } from './Docker'
import { Status } from './Overview'
import { serviceState } from './operations'
import { HostPage } from './HostPage'
import { Fleet } from './Fleet'
import { Header } from './Header'
import { Monitoring } from './Monitoring'
import './p1.css'
import { NetworkPage } from './Network'
import { Tabs } from './NetworkTools'
const categories = {
  records: tr('DNS records'),
  ...proxyTabs,
  certs: tr('Certificates'),
}
const pages = {
  dashboard: tr('Overview'),
  pve: 'Proxmox VE',
  settings: tr('Settings'),
  resources: tr('Resources'),
  services: tr('Services'),
  docker: 'Docker',
  network: tr('Network'),
  monitor: tr('Monitoring'),
  logs: tr('Log'),
  updates: tr('Updates'),
  reconcile: tr('Reconciliation'),
  deployment: tr('Deployment'),
  operations: tr('Activity'),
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
    domain: tr('Domain'),
    path: tr('Path'),
    upstream: tr('Destination'),
    tls: 'TLS',
    websocket: 'WebSocket',
    custom: tr('Personalized directives'),
    type: tr('Management'),
  },
  redirects: {
    domain: tr('Domain'),
    code: 'HTTP',
    upstream: tr('Destination'),
    preserve: tr('Path and query'),
    type: tr('Management'),
  },
  streams: {
    protocol: tr('Protocol'),
    listen: tr('Listening to NPM'),
    upstream: tr('Destination'),
    type: tr('Management'),
  },
  records: {
    name: tr('Name'),
    provider: tr('Provider'),
    record_type: tr('Type'),
    value: tr('Value'),
    ttl: 'TTL',
    type: tr('Management'),
  },
  routes: {
    domain: tr('Domain'),
    upstream: tr('Destination'),
    tls: 'TLS',
    websocket: 'WebSocket',
    type: tr('Management'),
  },
  certs: {
    domain: tr('Domain'),
    expires_at: tr('Expiration'),
    validity: tr('Validity'),
    type: tr('Management'),
  },
  services: {
    name: tr('Service'),
    domain: tr('Domain'),
    upstream: tr('Destination'),
    status: tr('Status'),
  },
  docker: {
    name: 'Container',
    stack: 'Stack',
    published: tr('Published ports'),
    cpu: 'CPU',
    ram: 'RAM',
    state: tr('Status'),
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
  if (k === 'preserve' || k === 'custom') return v ? tr('Yes') : tr('No')
  if (k === 'provider') return providerNames[v] ?? v
  if (k === 'record_type') return <span className={'code ' + v}>{v}</span>
  if (k === 'ttl') return v === 1 ? 'Auto' : v + ' s'
  if (
    ['expires_at', 'validity'].includes(k) &&
    !Number.isFinite(Date.parse(r.expires_at))
  )
    return tr('Unknown [feminine]')
  if (k === 'expires_at')
    return new Date(v).toLocaleDateString(locale, {
      day: 'numeric',
      month: 'short',
      year: 'numeric',
    })
  if (k === 'validity') {
    const days = Math.ceil((Date.parse(r.expires_at) - Date.now()) / 86400000)
    return (
      <Badge tone={days <= 0 ? 'danger' : days <= 30 ? 'warning' : 'success'}>
        {days <= 0 ? tr('Expired') : days + (' ' + tr('days'))}
      </Badge>
    )
  }
  if (typeof v === 'boolean') return v ? tr('Yes') : tr('No')
  return v
}
function Inventory({ kind, rows, open, title, onPort, initialQuery = '' }) {
  const render = kind === 'docker' ? (k, r) => dockerCell(k, r, onPort) : cell
  const [query, search] = useState(initialQuery),
    [origin, filter] = useState(''),
    [dnsProvider, selectDNS] = useState(''),
    [page, move] = useState(0),
    [sort, order] = useState<{ key?: string; dir?: number }>({})
  const dnsSources = kind === 'records'
    ? Object.entries(providerNames).filter(([id]) => rows.some((r) => r.provider === id))
    : []
  const filtered = rows.filter(
    (r) =>
      (dnsSources.length < 2 || !dnsProvider || dnsProvider === r.provider) &&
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
              locale,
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
              aria-label={tr('Search')}
              placeholder={
                kind === 'docker'
                  ? tr('Search containers…')
                  : tr('Search resources…')
              }
              value={query}
              onValueChange={(v) => {
                search(v)
                move(0)
              }}
            />
          </div>
          {dnsSources.length > 1 && (
            <div className="filter">
              <Picker
                aria-label={tr('Provider')}
                value={dnsProvider}
                onValueChange={(v) => {
                  selectDNS(v)
                  move(0)
                }}
                options={[['', tr('All providers')], ...dnsSources]}
              />
            </div>
          )}
          {categories[kind] && (
            <div className="filter">
              <Picker
                aria-label={tr('Management')}
                value={origin}
                onValueChange={(v) => {
                  filter(v)
                  move(0)
                }}
                options={[
                  ['', tr('All management')],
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
              {Object.entries<string>(columns[kind]).map(([k, label]) => {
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
                        order({
                          key,
                          dir: sort.key === key ? -sort.dir : 1,
                        })
                        move(0)
                      }}
                    >
                      {label}
                      <Icon />
                    </button>
                  </th>
                )
              })}
              <th aria-label={tr('Actions')} />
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
                          ? ' ' + tr('· Disabled [permission]')
                          : r.pending
                            ? ' ' + tr('· Waiting')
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
                    aria-label={tr('Details') + ' ' + (r.name || r.domain)}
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
          title={kind === 'docker' ? tr('No containers') : tr('No resources')}
          description={
            rows.length
              ? tr('Try to change search or filter.')
              : tr('There are no elements in this section yet.')
          }
        />
      )}
      <div className="pagination">
        <span>
          {total ? start + 1 : 0}–{Math.min(start + size, total)} {tr('of')}{' '}
          {total}
        </span>
        <div className="line">
          <Button
            variant="secondary"
            size="sm"
            aria-label={tr('Previous')}
            disabled={!current}
            onClick={() => move(current - 1)}
          >
            <ChevronLeft />
          </Button>
          {current + 1} / {last + 1}
          <Button
            variant="secondary"
            size="sm"
            aria-label={tr('Next page')}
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
    '#/providers': '#/settings',
    '#/manage/networks': '#/docker/shared',
    '#/network/shared': '#/docker/shared',
  }
  const [original, params] = location.hash.split('?')
  const path = Object.hasOwn(legacy, original) ? legacy[original] : original
  if (path !== original)
    history.replaceState(null, '', path + (params ? '?' + params : ''))
  const [, section, detail, id, container] = path.split('/')
  const page = Object.hasOwn(pages, section) ? section : 'dashboard'
  return {
    page,
    tab: page === 'resources' ? id : detail,
    planId: page === 'operations' ? id : null,
    logKey:
      page === 'logs' &&
      /^\d+$/.test(detail) &&
      /^(host|[a-f0-9]{64})$/.test(id)
        ? detail + ':' + id
        : '',
    deploymentPath:
      page === 'deployment'
        ? {
            projectId: id,
            section: container,
          }
        : null,
    focusDevice:
      page === 'network' ? new URLSearchParams(params).get('device') : null,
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
        ? {
            host: id,
            name: container,
          }
        : null,
    container:
      page === 'docker' &&
      detail === 'container' &&
      /^[0-9]+$/.test(id) &&
      /^[a-zA-Z0-9_-]+$/.test(container || '')
        ? {
            host: id,
            id: container,
          }
        : null,
    filesView: detail === 'host' && container === 'files',
    consoleView: detail === 'host' && container === 'console',
    portHost: page === 'network' && detail === 'ports' ? id : null,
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
  return (
    <ThemeProvider
      locale={locale}
      messages={uiMessages}
      theme={dark ? 'dark' : 'light'}
    >
      <Pilot dark={dark} toggleTheme={() => theme(!dark)} />
    </ThemeProvider>
  )
}
function Pilot({ dark, toggleTheme }) {
  const [auth, authorize] = useState(!!sessionStorage.getItem('pilot.session'))
  const [
    {
      page,
      tab,
      planId,
      logKey,
      deploymentPath,
      hostId,
      portHost,
      consoleView,
      filesView,
      container,
      serviceId,
      resource: category,
      resourceQuery,
      focusDevice,
      stacks,
    },
    setRoute,
  ] = useState(route)
  const [selectedHost, rememberHost] = useState<Record<string, string>>(() =>
    hostId || container
      ? {
          [page]: hostId || container.host,
        }
      : {},
  )
  useEffect(() => {
    function changed() {
      const next = route()
      if (next.hostId || next.container)
        rememberHost((old) => ({
          ...old,
          [next.page]: next.hostId || next.container.host,
        }))
      if (next.focusDevice) setSubnet('infrastructure')
      setRoute(next)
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
  const [subnet, setSubnet] = useState(focusDevice ? 'infrastructure' : '')
  const [data, setData] = useState<Inventory>({}),
    [errors, setErrors] = useState<Record<string, string>>({}),
    [loading, load] = useState(false),
    [version, reload] = useState(0)
  const inventoryPage = ['docker', 'network'].includes(page)
  function logout() {
    setSetup(null)
    endSession().catch(() => {})
    authorize(false)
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
    if (!inventoryPage || !auth) return
    let active = true
    load(true)
    const keys =
      page === 'network'
        ? ['network', 'interfaces', 'docker', 'services']
        : hostId
          ? ['network', 'docker', 'services']
          : ['docker', 'services']
    if (page === 'network' && !hostId && (!tab || tab === 'map'))
      keys.push('gateway', 'topology')
    if (page === 'docker' && tab === 'shared') keys.push('interfaces')
    Promise.allSettled(keys.map(list)).then((results) => {
      if (!active) return
      const next: Inventory = {},
        fail: Record<string, string> = {}
      results.forEach((v, i) => {
        if (v.status === 'fulfilled') next[keys[i]] = v.value
        else fail[keys[i]] = v.reason.message
      })
      setData(next)
      setErrors(fail)
      load(false)
    })
    return () => {
      active = false
    }
  }, [page, tab, hostId, version, auth])
  useEffect(() => {
    if (!inventoryPage || !auth) return
    const timer = setInterval(() => {
      if (!document.hidden) reload((v) => v + 1)
    }, 15000)
    return () => clearInterval(timer)
  }, [inventoryPage, auth])
  function refresh() {
    reload((v) => v + 1)
  }
  const configuring = setup?.initial || (auth && setup?.step < 7)
  return (
    <>
      <Header
        auth={auth && !configuring && !!setup}
        page={page}
        category={category}
        dark={dark}
        toggleTheme={toggleTheme}
        logout={logout}
      />
      {!setup ? (
        <main className="wrap">
          {setupError ? (
            <>
              <Alert tone="danger">{setupError}</Alert>
              <Button onClick={() => location.reload()}>{tr('Retry')}</Button>
            </>
          ) : (
            tr('Loading…')
          )}
        </main>
      ) : configuring || (auth && page === 'settings') ? (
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
          onLogin={() => {
            setSetup(null)
            authorize(true)
          }}
        />
      ) : page === 'deployment' ? (
        <ServerDeployment tab={tab} {...deploymentPath} />
      ) : page === 'pve' ? (
        <PVE />
      ) : page === 'reconcile' ? (
        <Reconciliation />
      ) : page === 'operations' ? (
        <Operations key={planId || tab} planId={planId} />
      ) : ['dashboard', 'services', 'resources'].includes(page) ? (
        <Catalog
          proxyIP={setup?.settings?.PILOT_PROXY_IP}
          key={[page, resourceGroup(category), serviceId, resourceQuery].join(
            '/',
          )}
          page={page}
          kind={category}
          id={serviceId}
          query={resourceQuery}
          Inventory={Inventory}
        />
      ) : !inventoryPage && !['logs', 'updates', 'monitor'].includes(page) ? (
        <ServerHome address={setup?.settings?.address} />
      ) : (
        <main className="wrap">
          {page === 'updates' || page === 'logs' ? (
            <Fleet key={page + logKey} page={page} logKey={logKey} />
          ) : page === 'monitor' ? (
            <Monitoring key={tab} section={tab} />
          ) : hostId ? (
            <HostPage
              key={page + hostId}
              source={page}
              filesView={filesView}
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
              {!container && (
                <div className="heading">
                  <div>
                    <h1>{pages[page]}</h1>
                    <p>
                      {page === 'docker'
                        ? tab === 'shared'
                          ? tr(
                              'Check the ports and containers that share the network of another container.',
                            )
                          : tab === 'volumes'
                            ? tr(
                                'Explore Docker volumes and container-mounted routes.',
                              )
                            : tr(
                                'Prepare and confirm operations on container and stack Compose.',
                              )
                        : page === 'network'
                          ? tab === 'ports'
                            ? tr(
                                'Check available ports and listening services on each host.',
                              )
                            : tab === 'router'
                              ? tr(
                                  'Mobile connection, local network and router devices.',
                                )
                              : tr(
                                  'Select a network to browse host interfaces and traffic.',
                                )
                          : tr('Services exposed by Pilot.')}
                    </p>
                  </div>
                  <div className="actions">
                    {!(page === 'network' && tab === 'router') && (
                      <Button
                        variant="secondary"
                        disabled={loading}
                        onClick={refresh}
                      >
                        <RefreshCw className={loading ? 'spin' : ''} />
                        {tr('Refresh')}
                      </Button>
                    )}
                  </div>
                </div>
              )}
              {page === 'docker' && !container && !stacks && (
                <Tabs
                  items={{
                    docker: 'Container',
                    shared: tr('Network dependencies'),
                    volumes: tr('Volumes'),
                  }}
                  value={tab || 'docker'}
                  select={(k) => navigate(k === 'docker' ? k : 'docker/' + k)}
                />
              )}
              {page === 'docker' && ['shared', 'volumes'].includes(tab) ? (
                errors.docker ? (
                  <Alert tone="danger">{errors.docker}</Alert>
                ) : !data.docker ? (
                  <p>{tr('Loading…')}</p>
                ) : tab === 'volumes' ? (
                  <Volumes hosts={data.docker} version={version} />
                ) : (
                  <ServerNetworks
                    hosts={data.docker}
                    samples={data.interfaces}
                  />
                )
              ) : page === 'network' &&
                (tab === 'router' ||
                  data.gateway?.router ||
                  data.topology ||
                  data.network ||
                  data.docker ||
                  data.interfaces) ? (
                <NetworkPage
                  tab={tab}
                  key={focusDevice || page}
                  initialHost={focusDevice || selectedHost.network}
                  portHost={portHost}
                  subnet={subnet}
                  setSubnet={setSubnet}
                  data={data}
                  errors={errors}
                />
              ) : errors[page] ? (
                <Alert tone="danger" title={tr('Could not load resources')}>
                  {errors[page]}
                </Alert>
              ) : page === 'docker' && data.docker ? (
                <Docker
                  proxyIP={setup?.settings?.PILOT_PROXY_IP}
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
              ) : (
                <p>{tr('Loading…')}</p>
              )}
            </>
          )}
        </main>
      )}
    </>
  )
}
createRoot(document.getElementById('root')).render(<App />)
