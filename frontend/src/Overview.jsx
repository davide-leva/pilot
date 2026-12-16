import React, { useEffect, useMemo, useState } from 'react'
import {
  Alert,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  EmptyState,
  Input,
} from '@avel/ui'
import {
  RefreshCw,
  Server,
  Container,
  Globe,
  ShieldCheck,
  ArrowRight,
  ArrowLeft,
  Network,
  Layers,
  Boxes,
  GitCompareArrows,
  Activity,
  ExternalLink,
  Wrench,
  Clock,
  ChevronRight,
} from 'lucide-react'
import { overview, reconcile, setMaintenance, demo } from './api'
import {
  audit,
  serviceTarget,
  serviceState,
  states,
  names,
  needsReview,
  validity,
} from './operations'
import { address, bytes, percent } from './dockerData'
import { Artwork } from './Artwork'
import './overview.css'

const sourceNames = {
  records: 'DNS',
  routes: 'Proxy',
  certs: 'Certificati',
  services: 'Servizi',
  ingress: 'Indirizzo di ingresso',
  docker: 'Docker',
  activities: 'Attività',
}
export function Status({ value }) {
  return <Badge tone={value[1]}>{value[0]}</Badge>
}
export function Confirm({ title, description, action, run, close, children }) {
  const [busy, setBusy] = useState(false),
    [error, fail] = useState('')
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) close()
      }}
    >
      <DialogContent>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
        {children}
        {error && <Alert tone="danger">{error}</Alert>}
        <footer>
          <Button variant="secondary" disabled={busy} onClick={close}>
            Annulla
          </Button>
          <Button
            disabled={busy}
            onClick={async () => {
              setBusy(true)
              try {
                await run()
                close()
              } catch (e) {
                fail(e.message)
                setBusy(false)
              }
            }}
          >
            {busy ? 'Operazione in corso…' : action}
          </Button>
        </footer>
      </DialogContent>
    </Dialog>
  )
}
export function Metric({ title, count, caption, kind, href, containers }) {
  return (
    <a className={'panel ' + kind} href={href}>
      <Artwork kind={kind} containerCount={containers} id={'summary-' + kind} />
      <span>{title}</span>
      <strong>{count}</strong>
      <small>{caption}</small>
    </a>
  )
}
function ResourceMeter({ label, text, value }) {
  return (
    <div className="summary-meter">
      <div className="line">
        <strong>{label}</strong>
        <span>{text}</span>
      </div>
      {Number.isFinite(value) && (
        <progress max={100} value={value} aria-label={label} />
      )}
    </div>
  )
}
function Dashboard({ data, rows }) {
  const hosts = data.docker || [],
    services = data.services || [],
    certs = data.certs || []
  const online = hosts.filter((h) => h.stats?.reachable)
  const containers = hosts.flatMap((h) => h.containers || [])
  const running = containers.filter((c) => c.state === 'running').length
  const bad = services.filter((s) => serviceState(s)[1] === 'danger')
  const changes = rows.filter(needsReview)
  const warnings = certs.filter((c) =>
    ['expired', 'expiring'].includes(validity(c)),
  )
  const updates = hosts.flatMap((host) =>
    (host.containers || [])
      .filter((c) => c.image_update?.available && !c.image_update.stale)
      .map((c) => ({ host, c })),
  )
  const activity = [...(data.activities || [])].sort(
    (a, b) => Date.parse(b.started_at) - Date.parse(a.started_at),
  )
  const cpuHosts = online.filter((h) => Number.isFinite(h.stats.cpu_usage))
  const cpu =
    cpuHosts.reduce((sum, h) => sum + h.stats.cpu_usage, 0) / cpuHosts.length
  function capacity(key, label) {
    const measured = online.filter(
      (h) =>
        h.stats[key + '_total'] > 0 && Number.isFinite(h.stats[key + '_usage']),
    )
    const total = measured.reduce((sum, h) => sum + h.stats[key + '_total'], 0)
    const used = measured.reduce((sum, h) => sum + h.stats[key + '_usage'], 0)
    return (
      <ResourceMeter
        label={label}
        value={(100 * used) / total}
        text={total ? bytes(used) + ' / ' + bytes(total) : '—'}
      />
    )
  }
  return (
    <>
      <div className="summary-cards">
        <Metric
          title="Host Docker"
          count={data.docker ? online.length + ' / ' + hosts.length : '—'}
          caption="Raggiungibili"
          kind="routes"
          href="#/network"
        />
        <Metric
          title="Container"
          containers={containers.length}
          count={data.docker ? running + ' / ' + containers.length : '—'}
          caption={containers.length - running + ' non attivi'}
          kind="docker"
          href="#/docker"
        />
        <Metric
          title="Servizi"
          count={
            data.services
              ? services.filter(
                  (s) => s.status?.code === 'up' && s.enabled && !s.maintenance,
                ).length +
                ' / ' +
                services.length
              : '—'
          }
          caption={bad.length + ' con problemi'}
          kind="records"
          href="#/services"
        />
        <Metric
          title="Certificati"
          count={data.certs ? certs.length : '—'}
          caption={warnings.length + ' scaduti o entro 30 gg'}
          kind="certs"
          href="#/resources/certs"
        />
      </div>
      <div className="overview-grid">
        <section className="panel">
          <div className="line">
            <Activity />
            <h2>Stato degli host</h2>
          </div>
          <div className="summary-meters">
            <ResourceMeter label="CPU media" text={percent(cpu)} value={cpu} />
            {capacity('ram', 'Memoria')}
            {capacity('disk', 'Disco')}
          </div>
          {hosts.map((h) => (
            <a
              className="summary-line"
              key={h.id}
              href={'#/docker/host/' + h.id}
            >
              <Server />
              <strong>{h.name}</strong>
              <span>{h.stats?.num_containers ?? '—'} container</span>
              <Badge
                tone={
                  !h.stats
                    ? 'neutral'
                    : h.stats.reachable
                      ? 'success'
                      : 'danger'
                }
              >
                {!h.stats ? 'N/D' : h.stats.reachable ? 'Online' : 'Offline'}
              </Badge>
              <ChevronRight />
            </a>
          ))}
          {!hosts.length && <p>Nessun host disponibile</p>}
          {hosts.map((h) =>
            h.containers
              ?.filter((c) => c.state !== 'running')
              .map((c) => (
                <a
                  key={h.id + ':' + c.id}
                  className="summary-line"
                  href={'#/docker/container/' + h.id + '/' + c.id}
                >
                  <Container />
                  <strong>{c.names?.[0]?.replace(/^\//, '') || c.id}</strong>
                  <span>{h.name}</span>
                  <Badge tone="warning">
                    {{
                      exited: 'Terminato',
                      paused: 'In pausa',
                      restarting: 'In riavvio',
                      created: 'Creato',
                      dead: 'Errore',
                    }[c.state] ||
                      c.state ||
                      'N/D'}
                  </Badge>
                  <ChevronRight />
                </a>
              )),
          )}
        </section>
        <section className="panel">
          <div className="line">
            <GitCompareArrows />
            <h2>Da verificare</h2>
          </div>
          <a className="summary-line" href="#/reconcile">
            <Layers />
            <strong>Risorse</strong>
            <span>{changes.length} segnalazioni</span>
            <ChevronRight />
          </a>
          {bad.map((s) => (
            <a className="summary-line" key={s.id} href={'#/services/' + s.id}>
              <Globe />
              <strong>{s.name}</strong>
              <Status value={serviceState(s)} />
              <ChevronRight />
            </a>
          ))}
          {warnings.map((c, i) => (
            <a
              key={i}
              className="summary-line"
              href={'#/resources/certs?q=' + encodeURIComponent(c.domain)}
            >
              <ShieldCheck />
              <strong>{c.domain}</strong>
              <Status value={states[validity(c)]} />
              <ChevronRight />
            </a>
          ))}
          {!bad.length && !warnings.length && !changes.length && (
            <p>Nessun problema rilevato nei dati disponibili.</p>
          )}
        </section>
        <section className="panel">
          <div className="line">
            <Container />
            <h2>
              <a className="host-link" href="#/updates">
                Aggiornamenti immagini · {updates.length}
                <ChevronRight />
              </a>
            </h2>
          </div>
          {updates.map(({ host, c }) => (
            <a
              key={host.id + ':' + c.id}
              className="summary-line"
              href={stackLink(host, c)}
            >
              <Boxes />
              <strong>{c.names?.[0]?.replace(/^\//, '') || c.id}</strong>
              <span>
                {host.name} · {c.image_update.latest_version || 'Disponibile'}
              </span>
              <ChevronRight />
            </a>
          ))}
          {!updates.length && <p>Nessun aggiornamento segnalato</p>}
        </section>
        <section className="panel">
          <div className="line">
            <Clock />
            <h2>Attività recenti</h2>
          </div>
          {activity.slice(0, 6).map((a) => (
            <div key={a.id} className="summary-line">
              <strong>
                {a.title ||
                  [a.container_name, a.state, a.phase]
                    .filter(Boolean)
                    .join(' · ')}
              </strong>
              <span>{new Date(a.started_at).toLocaleString('it')}</span>
            </div>
          ))}
          {!activity.length && <p>Nessuna attività registrata</p>}
        </section>
      </div>
    </>
  )
}
function stackLink(host, c) {
  const stack = c.labels?.['com.docker.compose.project']
  return stack
    ? '#/docker/stacks/' + host.id + '/' + encodeURIComponent(stack)
    : '#/docker/container/' + host.id + '/' + c.id
}
function Service({ data, rows, id, refresh }) {
  const s = data.services?.find((s) => String(s.id) === id)
  const [selected, choose] = useState(null),
    [confirm, ask] = useState(false)
  if (!s)
    return (
      <EmptyState
        title="Servizio non disponibile"
        actions={<a href="#/services">Torna ai servizi</a>}
      />
    )
  const { host, container: c } = serviceTarget(s, data.docker)
  const stack = c?.labels?.['com.docker.compose.project']
  const resources = rows.filter((r) => r.service?.id === s.id)
  const chain = resources.map((r) => ({
    title: names[r.kind],
    icon: { records: Globe, routes: Network, certs: ShieldCheck }[r.kind],
    label:
      r.kind === 'records'
        ? r.found?.value
        : r.kind === 'routes'
          ? r.found?.upstream
          : r.found?.domain,
    status: states[r.state],
    details: [
      ['Configurazione prevista', r.desired],
      ['Rilevato sul provider', r.actual],
      ['Provider', r.kind === 'records' ? 'Cloudflare' : 'Nginx Proxy Manager'],
    ],
    href:
      r.found &&
      '#/resources/' +
        r.kind +
        '?q=' +
        encodeURIComponent(
          (r.kind === 'records' ? r.found.name : r.found.domain) || s.domain,
        ),
  }))
  if (host || s.docker_env_id)
    chain.push({
      title: 'Host',
      icon: Server,
      label: host?.name,
      status: host?.stats
        ? [
            host.stats.reachable ? 'Online' : 'Offline',
            host.stats.reachable ? 'success' : 'danger',
          ]
        : states.unknown,
      details: [
        ['Indirizzo', host && address(host)],
        ['Container', host?.stats?.num_containers],
      ],
      href: host && '#/docker/host/' + host.id,
    })
  if (c || s.docker_container_id)
    chain.push({
      title: 'Container',
      icon: Container,
      label: c?.names?.[0]?.replace(/^\//, ''),
      status: c
        ? c.state === 'running'
          ? ['Attivo', 'success']
          : [c.state, 'danger']
        : host?.containers
          ? states.missing
          : states.unknown,
      details: [
        ['Immagine', c?.image],
        ['Stack', stack],
        ['CPU', percent(c?.stats?.cpu_usage)],
        ['Memoria', bytes(c?.stats?.ram_usage)],
      ],
      href: c && '#/docker/container/' + host.id + '/' + c.id,
    })
  const active =
    chain[selected] ||
    chain.find((n) => ['warning', 'danger'].includes(n.status[1])) ||
    chain[0]
  const url = (s.tls ? 'https://' : 'http://') + s.domain
  return (
    <>
      <div className="service-intro panel">
        <div>
          <div className="line">
            <h2>{s.name}</h2>
            <Status value={serviceState(s)} />
          </div>
          <a className="host-link" href={url} target="_blank" rel="noreferrer">
            {s.domain}
            <ExternalLink />
          </a>
          {s.status?.message && <p>{s.status.message}</p>}
        </div>
        <Button
          variant="secondary"
          disabled={!s.enabled}
          onClick={() => ask(true)}
        >
          <Wrench />
          {s.maintenance ? 'Termina manutenzione' : 'Attiva manutenzione'}
        </Button>
      </div>
      <section className="panel dependencies">
        <h2>Dipendenze</h2>
        <div className="dependency-flow">
          {chain.map(({ title, status, icon: Icon, label }, i) => (
            <button
              key={title}
              aria-pressed={active === chain[i]}
              onClick={() => choose(i)}
            >
              <Icon />
              <strong>{title}</strong>
              <span>{label || '—'}</span>
              <Status value={status} />
            </button>
          ))}
        </div>
        {!chain.length && <p>Servizio disabilitato senza dipendenze attive.</p>}
      </section>
      <div className="overview-grid">
        {active && (
          <section className="panel">
            <div className="line">
              <h2>{active.title}</h2>
              {active.href && (
                <a className="host-link" href={active.href}>
                  Apri <ArrowRight />
                </a>
              )}
            </div>
            {active.details.map(([key, value]) => (
              <div className="summary-line" key={key}>
                <span>{key}</span>
                <strong>{value ?? '—'}</strong>
              </div>
            ))}
          </section>
        )}
        <section className="panel">
          <div className="line">
            <h2>Esposizione</h2>
            <a className="host-link" href={'#/reconcile/' + s.id}>
              Verifica risorse <ArrowRight />
            </a>
          </div>
          {[
            ['Destinazione', s.upstream],
            ['TLS', s.tls ? 'Attivo' : 'Disattivato'],
            ['WebSocket', s.websocket ? 'Attivo' : 'Disattivato'],
          ].map(([label, value]) => (
            <div key={label} className="summary-line">
              <span>{label}</span>
              <strong>{value}</strong>
            </div>
          ))}
          {stack && (
            <a className="summary-line" href={stackLink(host, c)}>
              <span>Stack</span>
              <strong>{stack}</strong>
              <ChevronRight />
            </a>
          )}
        </section>
      </div>
      {confirm && (
        <Confirm
          title={s.maintenance ? 'Termina manutenzione' : 'Attiva manutenzione'}
          description={
            s.maintenance
              ? 'Ripristinare la destinazione di ' + s.domain + '?'
              : 'Pilot mostrerà la pagina di manutenzione al posto di ' +
                s.domain +
                '.'
          }
          action="Conferma"
          close={() => ask(false)}
          run={async () => {
            await setMaintenance(s, !s.maintenance)
            refresh()
          }}
        />
      )}
    </>
  )
}
function Reconciliation({ rows, errors, id, data, refresh, loading }) {
  const [filter, setFilter] = useState(id ? 'all' : 'issues'),
    [query, search] = useState(''),
    [confirm, ask] = useState(false),
    [message, notify] = useState('')
  const scoped = id ? rows.filter((r) => String(r.service?.id) === id) : rows
  const filters = {
    issues: ['Da verificare', needsReview],
    all: ['Tutte', () => true],
    ok: ['Sincronizzate', (r) => r.state === 'ok'],
    external: ['Esterne', (r) => r.state === 'external'],
  }
  const visible = scoped
    .filter(filters[filter][1])
    .filter((r) =>
      [
        r.name,
        r.service?.name,
        names[r.kind],
        states[r.state][0],
        r.actual,
        r.desired,
      ]
        .join(' ')
        .toLowerCase()
        .includes(query.toLowerCase()),
    )
  const pending = rows.filter(needsReview)
  const blocked =
    !data.ingress ||
    Object.keys(errors).length > 0 ||
    rows.some((r) => r.state === 'conflict') ||
    loading
  return (
    <>
      <div className="service-intro panel">
        <div>
          <h2>
            {id
              ? data.services?.find((s) => String(s.id) === id)?.name ||
                'Servizio'
              : pending.length + ' risorse da verificare'}
          </h2>
          <p>
            {id
              ? 'Vista limitata al servizio selezionato.'
              : 'Confronto tra configurazione Pilot, Cloudflare e Nginx Proxy Manager.'}
          </p>
        </div>
        {id ? (
          <a className="host-link" href="#/reconcile">
            Tutte le risorse <ArrowRight />
          </a>
        ) : (
          <Button disabled={blocked} onClick={() => ask(true)}>
            <RefreshCw />
            Riconcilia
          </Button>
        )}
      </div>
      {blocked && !loading && (
        <Alert tone="warning">
          Prima di procedere, risolvi i conflitti e verifica che tutte le
          origini siano disponibili.
        </Alert>
      )}
      {message && <Alert tone="info">{message}</Alert>}
      <section className="panel audit-list">
        <div className="toolbar">
          <div className="periods">
            {Object.entries(filters).map(([k, [label, match]]) => (
              <button
                key={k}
                aria-pressed={filter === k}
                onClick={() => setFilter(k)}
              >
                {label} · {scoped.filter(match).length}
              </button>
            ))}
          </div>
          <div className="search">
            <Input
              type="search"
              aria-label="Cerca differenze"
              placeholder="Cerca dominio o stato…"
              value={query}
              onValueChange={search}
            />
          </div>
        </div>
        <div className="scroll">
          <table>
            <thead>
              <tr>
                {['Risorsa', 'Stato', 'Previsto da Pilot', 'Rilevato'].map(
                  (t) => (
                    <th key={t}>{t}</th>
                  ),
                )}
              </tr>
            </thead>
            <tbody>
              {visible.map((r, i) => (
                <tr key={i}>
                  <td>
                    <strong>
                      {r.service ? (
                        <a href={'#/services/' + r.service.id}>{r.name}</a>
                      ) : (
                        r.name
                      )}
                    </strong>
                    <small>
                      {names[r.kind]}
                      {r.service ? ' · ' + r.service.name : ''}
                    </small>
                  </td>
                  <td>
                    <Status value={states[r.state]} />
                  </td>
                  <td>{r.desired}</td>
                  <td>{r.actual}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {!visible.length && (
          <EmptyState
            title={
              query ? 'Nessun risultato' : 'Nessuna risorsa in questa vista'
            }
          />
        )}
      </section>
      {confirm && (
        <Confirm
          title="Riconcilia tutta l’infrastruttura"
          description="Pilot ricalcola il piano sul server. L’operazione comprende anche le risorse nascoste dai filtri e può creare, aggiornare o rimuovere record gestiti. Il confronto visibile è indicativo."
          action="Avvia riconciliazione"
          close={() => ask(false)}
          run={async () => {
            await reconcile()
            notify(
              demo
                ? 'Riconciliazione demo completata. Le scadenze restano visibili.'
                : 'Richiesta accodata. Aggiorna la vista per controllare lo stato sui provider.',
            )
            refresh()
          }}
        >
          <div className="confirm-list">
            {pending.map((r, i) => (
              <div className="summary-line" key={i}>
                {names[r.kind]} · {r.name}
                <Status value={states[r.state]} />
              </div>
            ))}
          </div>
        </Confirm>
      )}
    </>
  )
}

export function Overview({ page, id }) {
  const [result, setResult] = useState(null),
    [version, reload] = useState(0)
  const refresh = () => reload((v) => v + 1)
  useEffect(() => {
    let active = true
    overview(page, id).then((value) => {
      if (active) setResult({ ...value, version })
    })
    return () => {
      active = false
    }
  }, [page, id, version])
  const rows = useMemo(() => (result ? audit(result.data) : []), [result])
  const loading = result?.version !== version
  const title = {
    dashboard: 'Panoramica',
    services: 'Dettaglio servizio',
    reconcile: 'Riconciliazione',
  }[page]
  return (
    <div className="overview">
      {id && (
        <a
          href={page === 'services' ? '#/services' : '#/services/' + id}
          className="back"
        >
          <ArrowLeft />
          {page === 'services' ? 'Servizi' : 'Dettaglio servizio'}
        </a>
      )}
      <div className="heading">
        <div>
          <h1>{title}</h1>
          {page === 'dashboard' && (
            <p>Stato dei servizi e delle risorse della tua infrastruttura.</p>
          )}
        </div>
        <Button variant="secondary" disabled={loading} onClick={refresh}>
          <RefreshCw className={loading ? 'spin' : ''} />
          Aggiorna
        </Button>
      </div>
      {!result ? (
        <p>Caricamento…</p>
      ) : (
        <>
          {Object.entries(result.errors).map(([k, error]) => (
            <Alert key={k} tone="warning" title={sourceNames[k] || k}>
              {error}
            </Alert>
          ))}
          {page === 'dashboard' ? (
            <Dashboard {...result} rows={rows} />
          ) : page === 'services' ? (
            <Service {...result} id={id} rows={rows} refresh={refresh} />
          ) : (
            <Reconciliation
              {...result}
              id={id}
              rows={rows}
              refresh={refresh}
              loading={loading}
            />
          )}
        </>
      )}
    </div>
  )
}
