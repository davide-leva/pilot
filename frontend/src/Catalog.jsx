import React, { useEffect, useState } from 'react'
import {
  Alert,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  FormField,
  Input,
} from '@avel/ui'
import {
  Activity,
  Boxes,
  Link2,
  Plus,
  RefreshCw,
  Pencil,
  Trash2,
} from 'lucide-react'
import {
  lab,
  list,
  containers,
  providerList,
  configureProvider,
  syncProvider,
  catalogResources,
  comparison,
  editExpected,
  planProvider,
  changeResource,
  labGit,
  confirmProvider,
  saveService,
  publishService,
} from './api'
import { Picker } from './Picker'
import { AgentList } from './ServerHome'
import { Metric, Status, Confirm } from './Overview'
import { serviceState } from './operations'
import { labels } from './Dialogs'
import { endpoint } from './dockerData'
import './catalog.css'

const titles = {
  locations: 'Percorsi',
  redirects: 'Redirect',
  streams: 'Stream TCP/UDP',
  records: 'Record DNS',
  routes: 'Record proxy',
  certs: 'Certificati',
}
const createLabel = {
  routes: 'Nuovo proxy',
  records: 'Nuovo record DNS',
  redirects: 'Nuovo redirect',
  streams: 'Nuovo stream',
  certs: 'Nuovo certificato',
  locations: 'Nuovo percorso',
}
const providers = { cloudflare: 'Cloudflare', npm: 'Nginx Proxy Manager' }
const source = (kind) => (kind === 'records' ? 'cloudflare' : 'npm')
const date = (value) => new Date(value).toLocaleString('it-IT')
function ProviderState({ item }) {
  const ready = item.status === 'ready'
  return (
    <Badge
      tone={
        ready ? 'success' : item.status === 'unknown' ? 'warning' : 'neutral'
      }
    >
      {ready
        ? 'Verificato'
        : item.status === 'unknown'
          ? 'Sconosciuto'
          : 'Da configurare'}
    </Badge>
  )
}

function Editor({
  title,
  description,
  close,
  save,
  children,
  disabled = false,
  submitLabel = 'Salva',
}) {
  const [error, fail] = useState(''),
    [busy, setBusy] = useState(false)
  async function submit(e) {
    e.preventDefault()
    setBusy(true)
    try {
      if ((await save(new FormData(e.currentTarget))) === false) {
        fail('')
        setBusy(false)
        return
      }
      close()
    } catch (e) {
      fail(e.message)
      setBusy(false)
    }
  }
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
        <form onSubmit={submit}>
          {children}
          {error && <Alert tone="danger">{error}</Alert>}
          <footer>
            <Button
              type="button"
              variant="secondary"
              disabled={busy}
              onClick={close}
            >
              Annulla
            </Button>
            <Button type="submit" disabled={busy || disabled}>
              {busy ? 'Salvataggio…' : submitLabel}
            </Button>
          </footer>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ServicePublication({ id, close, refresh }) {
  const [result, set] = useState(null)
  const [error, fail] = useState('')
  const [busy, wait] = useState(true)
  const [version, retry] = useState(0)
  useEffect(() => {
    let live = true
    wait(true)
    fail('')
    set(null)
    publishService(id)
      .then(
        (data) => {
          if (live) set(data)
        },
        (e) => {
          if (live) fail(e.message)
        },
      )
      .finally(() => {
        if (live) wait(false)
      })
    return () => {
      live = false
    }
  }, [id, version])
  async function apply() {
    wait(true)
    try {
      const confirmed = await publishService(id, result.plan)
      set(confirmed)
      refresh()
    } catch (e) {
      fail(e.message)
      refresh()
    } finally {
      wait(false)
    }
  }
  const p = result?.preview
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close()
      }}
    >
      <DialogContent>
        <DialogTitle>
          {result?.published
            ? 'DNS e proxy verificati'
            : 'Pubblica servizio esterno'}
        </DialogTitle>
        <DialogDescription>
          Il servizio è salvato nel catalogo.{' '}
          {result?.published
            ? 'Le risorse create da Pilot sono gestite dal servizio. Le risorse preesistenti mantengono la loro provenienza. La cache DNS può richiedere tempo per aggiornarsi.'
            : 'Controlla le risorse prima di confermare. Se chiudi, puoi riprendere dal dettaglio del servizio.'}
        </DialogDescription>
        {busy && (
          <p role="status">
            {p
              ? 'Pubblicazione e verifica in corso…'
              : 'Controllo di Cloudflare e Nginx Proxy Manager…'}
          </p>
        )}
        {p && (
          <div className="plan">
            <strong>{p.domain}</strong>
            <p>
              Nginx Proxy Manager ·{' '}
              {result.published
                ? 'Verificato'
                : p.route_key
                  ? 'Verifica proxy esistente'
                  : 'Crea proxy'}
              <br />
              {p.upstream}
            </p>
            <small>
              {p.tls ? 'HTTPS' : 'HTTP'}{' '}
              {p.certificate ? '· Certificato #' + p.certificate : ''} ·
              WebSocket {p.websocket ? 'attivo' : 'disattivo'}
            </small>
            <p>
              Cloudflare ·{' '}
              {result.published
                ? 'Verificato'
                : p.record_key
                  ? 'Verifica record esistente'
                  : 'Crea record'}
              <br />
              {p.type} → {p.target} · Solo DNS
            </p>
            {!result.published && (
              <Alert tone="warning">
                Il proxy renderà il servizio accessibile a chi raggiunge{' '}
                {p.target}.{' '}
                {p.endpoint.startsWith('http:')
                  ? 'La connessione al pannello NPM usa HTTP.'
                  : ''}
              </Alert>
            )}
          </div>
        )}
        {error && <Alert tone="danger">{error}</Alert>}
        <footer>
          <Button variant="secondary" disabled={busy} onClick={close}>
            {result?.published ? 'Chiudi' : 'Solo catalogo'}
          </Button>
          {error ? (
            <Button disabled={busy} onClick={() => retry((v) => v + 1)}>
              Ricalcola anteprima
            </Button>
          ) : (
            p &&
            !result.published && (
              <Button disabled={busy} onClick={apply}>
                Conferma DNS e proxy
              </Button>
            )
          )}
        </footer>
      </DialogContent>
    </Dialog>
  )
}

export function ServiceEditor({ item, close, refresh }) {
  const [saved, setSaved] = useState(null)
  const [targets, set] = useState([]),
    [error, fail] = useState('')
  const [target, select] = useState(
    item.docker_env_id
      ? item.docker_env_id + ':' + item.docker_container_id
      : '',
  )
  const [upstream, change] = useState(item.upstream || '')
  useEffect(() => {
    let live = true
    list('docker')
      .then(async (hosts) => {
        const rows = await Promise.allSettled(
          hosts
            .filter((h) => h.stats?.reachable)
            .map(async (h) =>
              (await containers(h)).map((c) => ({
                key: h.id + ':' + c.id,
                label:
                  h.name +
                  ' · ' +
                  (c.names?.[0]?.replace(/^\//, '') || c.id.slice(0, 12)),
                address: (c.ports || [])
                  .filter((p) => p.published && p.type === 'tcp')
                  .map((p) => endpoint(h, p))[0],
              })),
            ),
        )
        if (live) {
          set(rows.flatMap((r) => (r.status === 'fulfilled' ? r.value : [])))
          if (rows.some((r) => r.status === 'rejected'))
            fail('Inventario parziale. Alcuni host non sono disponibili.')
        }
      })
      .catch((e) => {
        if (live) fail(e.message)
      })
    return () => {
      live = false
    }
  }, [])
  const selected = targets.find((t) => t.key === target)
  async function save(form) {
    const [env, id] = target.split(':')
    const result = await saveService(item.id, {
      name: form.get('name'),
      domain: form.get('domain'),
      upstream,
      tls: form.has('tls'),
      websocket: form.has('websocket'),
      ...(target
        ? { docker_env_id: Number(env), docker_container_id: id }
        : {}),
    })
    refresh()
    if (!item.id && !target) {
      setSaved(result.id)
      return false
    }
  }
  if (saved)
    return <ServicePublication id={saved} close={close} refresh={refresh} />
  return (
    <Editor
      title={item.id ? 'Modifica servizio' : 'Nuovo servizio'}
      description={
        !item.id && !target
          ? 'Dopo il salvataggio Pilot prepara il record DNS e il proxy. Conferma l’anteprima per pubblicare.'
          : 'Le modifiche al catalogo non sovrascrivono le risorse dei provider.'
      }
      submitLabel={
        !item.id && !target ? 'Salva e prepara DNS e proxy' : 'Salva'
      }
      save={save}
      close={close}
      disabled={!!target && !selected}
    >
      <FormField label="Nome">
        <Input name="name" required maxLength={120} defaultValue={item.name} />
      </FormField>
      <FormField label="Dominio">
        <Input
          name="domain"
          required
          placeholder="app.example.com"
          defaultValue={item.domain}
        />
      </FormField>
      <FormField label="Origine">
        <Picker
          aria-label="Origine"
          options={[
            ['', 'Destinazione esterna'],
            ...(target && !selected
              ? [[target, item.docker_name || 'Container associato']]
              : []),
            ...targets.map((t) => [t.key, t.label]),
          ]}
          value={target}
          onValueChange={(v) => {
            if (v === target) return
            select(v)
            change(targets.find((t) => t.key === v)?.address || '')
          }}
        />
      </FormField>
      {target && !selected && (
        <p>
          Container non disponibile. Seleziona un’altra origine per sostituirlo.
        </p>
      )}
      {error && <Alert tone="warning">{error}</Alert>}
      <FormField label="Destinazione">
        <Input
          required
          type="url"
          name="upstream"
          placeholder="http://10.0.0.10:8080"
          value={upstream}
          onValueChange={change}
        />
      </FormField>
      <label>
        <input type="checkbox" name="tls" defaultChecked={item.tls ?? true} />{' '}
        TLS richiesto
      </label>
      <label>
        <input
          type="checkbox"
          name="websocket"
          defaultChecked={item.websocket}
        />{' '}
        WebSocket
      </label>
    </Editor>
  )
}

const resourceFields = {
  domain: 'Dominio',
  name: 'Nome DNS',
  value: 'Valore',
  ttl: 'TTL in secondi, 1 per automatico',
  path: 'Percorso',
  upstream: 'Destinazione',
  listen: 'Indirizzo e porta',
  tls: 'TLS',
  proxied: 'Proxy Cloudflare',
  websocket: 'WebSocket',
  preserve: 'Mantieni percorso',
  protocol: 'Protocollo',
  record_type: 'Tipo',
  code: 'Codice HTTP',
  expires_at: 'Scadenza',
  enabled: 'Attivo',
  key: 'Identificativo',
}

function ResourceMutation({ kind, provider, action, item, close, refresh }) {
  const [plan, review] = useState(null)
  const [record, choose] = useState('A')
  const [proto, protocol] = useState('tcp')
  const [code, redirect] = useState('301')
  const verb = { create: 'Crea', delete: 'Elimina', renew: 'Rinnova' }[action]
  const resource = {
    routes: 'proxy',
    redirects: 'redirect',
    certs: 'certificato',
    records: 'record DNS',
    locations: 'percorso',
    streams: 'stream',
  }[kind]
  async function save(form) {
    if (plan) {
      await changeResource({ id: plan.id })
      refresh()
      return
    }
    const input = Object.fromEntries(form)
    for (const key of ['tls', 'websocket', 'proxied', 'preserve'])
      if (input[key]) input[key] = true
    if (kind === 'records') {
      input.record_type = record
      input.ttl = Number(input.ttl)
    }
    if (kind === 'streams') input.protocol = proto
    if (kind === 'redirects') input.code = Number(code)
    review(
      await changeResource({
        revision: provider.revision,
        kind,
        action,
        item: item ? { key: item.key } : input,
      }),
    )
    return false
  }
  const fields = resourceFields
  function field(name, placeholder = '') {
    return (
      <FormField label={fields[name]}>
        <Input
          required
          name={name}
          placeholder={placeholder}
          defaultValue={name === 'ttl' ? '1' : undefined}
        />
      </FormField>
    )
  }
  function flag(name) {
    return (
      <label>
        <input type="checkbox" name={name} /> {fields[name]}
      </label>
    )
  }
  return (
    <Editor
      title={verb + ' ' + resource}
      description={
        plan
          ? 'Controlla i dati del provider. Il piano scade tra cinque minuti.'
          : action === 'create'
            ? 'La risorsa sarà statica. Potrai modificarla o eliminarla da Risorse.'
            : 'Pilot ricontrolla le dipendenze prima di procedere.'
      }
      submitLabel={plan ? 'Conferma sul provider' : 'Prepara piano'}
      save={save}
      close={close}
    >
      {plan || item ? (
        <dl>
          {Object.entries(plan?.item || item)
            .filter(([k, v]) => fields[k] && v !== '')
            .map(([k, v]) => (
              <div key={k}>
                <dt>{fields[k]}</dt>
                <dd>
                  {typeof v === 'boolean' ? (v ? 'Sì' : 'No') : String(v)}
                </dd>
              </div>
            ))}
        </dl>
      ) : (
        <>
          {kind === 'records' ? (
            <>
              {field('name', provider.zone)}
              <Picker
                aria-label="Tipo DNS"
                value={record}
                onValueChange={choose}
                options={['A', 'AAAA', 'CNAME'].map((x) => [x, x])}
              />
              {field('value')}
              {field('ttl')}
              {flag('proxied')}
            </>
          ) : kind === 'streams' ? (
            <>
              {field('listen', '0.0.0.0:2222')}
              <small>
                L’ascolto richiede il feed di inventario NPM. Usa 0.0.0.0 e la
                porta interna.
              </small>
              <Picker
                aria-label="Protocollo"
                value={proto}
                onValueChange={protocol}
                options={[
                  ['tcp', 'TCP'],
                  ['udp', 'UDP'],
                ]}
              />
            </>
          ) : (
            field('domain', 'app.example.org')
          )}
          {kind === 'locations' && (
            <>
              <small>Usa il dominio di un proxy statico creato in Pilot.</small>
              {field('path', '/api')}
            </>
          )}
          {!['records', 'certs'].includes(kind) &&
            field(
              'upstream',
              kind === 'streams'
                ? 'host:22'
                : kind === 'redirects'
                  ? 'https://example.org'
                  : 'http://host:8080',
            )}
          {['routes', 'redirects'].includes(kind) && flag('tls')}
          {kind === 'routes' && flag('websocket')}
          {kind === 'redirects' && (
            <>
              <Picker
                aria-label="Codice HTTP"
                value={code}
                onValueChange={redirect}
                options={['301', '302', '303', '307', '308'].map((x) => [x, x])}
              />
              {flag('preserve')}
            </>
          )}
        </>
      )}
      {kind === 'certs' &&
        action !== 'delete' &&
        (lab ? (
          <p>Il lab usa un certificato autofirmato.</p>
        ) : (
          <label>
            <input type="checkbox" required /> Autorizzo la richiesta a Let’s
            Encrypt tramite NPM e accetto i termini del servizio.
          </label>
        ))}
      {action === 'delete' && (
        <Alert tone="danger">
          La rimozione sul provider può interrompere il traffico ed è
          irreversibile.
        </Alert>
      )}
    </Editor>
  )
}

function ResourceEditor({ kind, item, services, close, mutate }) {
  const service = services.find((s) => s.id === item.service_id)
  const isStatic = item.type === 'static'
  const name = (item.domain || item.name || item.listen) + (item.path || '')
  const description = isStatic
    ? 'Creata manualmente in Pilot. Le modifiche sul provider richiedono conferma.'
    : item.type === 'managed'
      ? 'Questa risorsa segue la configurazione del servizio.'
      : 'Risorsa preesistente sul provider. Puoi consultarla qui e modificarla dal provider.'
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v) close()
      }}
    >
      <DialogContent>
        <DialogTitle>{name}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
        <Badge className={'origin ' + item.type}>
          {labels[item.type]}
          {!isStatic && ' · Sola lettura'}
        </Badge>
        <dl className="resource-facts">
          {Object.entries(item)
            .filter(
              ([k, v]) =>
                resourceFields[k] &&
                v != null &&
                v !== '' &&
                k !== 'key' &&
                (k !== 'websocket' || kind === 'routes') &&
                (k !== 'tls' || !['records', 'certs'].includes(kind)),
            )
            .map(([k, v]) => (
              <div key={k}>
                <dt>{resourceFields[k]}</dt>
                <dd>
                  {typeof v === 'boolean' ? (v ? 'Sì' : 'No') : String(v)}
                </dd>
              </div>
            ))}
        </dl>
        {item.type === 'managed' && item.service_id && (
          <a className="host-link" href={'#/services/' + item.service_id}>
            Apri servizio · {service?.name || item.service_id}
          </a>
        )}
        {isStatic && mutate && (
          <div className="actions">
            {kind === 'certs' ? (
              <Button onClick={() => mutate('renew')}>
                Rinnova certificato
              </Button>
            ) : (
              <Button onClick={() => mutate('edit')}>
                <Pencil />
                Modifica
              </Button>
            )}
            <Button variant="secondary" onClick={() => mutate('delete')}>
              <Trash2 />
              Elimina sul provider
            </Button>
          </div>
        )}
        <Button variant="ghost" onClick={close}>
          Chiudi
        </Button>
      </DialogContent>
    </Dialog>
  )
}

function Dashboard({ data, agentAddress }) {
  const { services, activities, docker } = data
  const counts = Object.assign(
    {},
    ...(data.providers || []).map(
      (p) =>
        p.counts &&
        Object.fromEntries(
          Object.entries(p.counts).filter(([, v]) => v != null),
        ),
    ),
  )
  const online = docker?.filter((h) => h.stats?.reachable)
  return (
    <>
      <div className="summary-cards">
        <Metric
          title="Servizi"
          count={services?.length ?? '—'}
          caption="Nel catalogo"
          kind="routes"
          href="#/services"
        />
        <Metric
          title="Host Docker"
          count={docker ? online.length + ' / ' + docker.length : '—'}
          containers={
            online?.reduce((n, h) => n + h.stats.num_containers, 0) || 0
          }
          caption="Raggiungibili"
          kind="docker"
          href="#/docker"
        />
        <Metric
          title="Record DNS"
          count={counts.records ?? '—'}
          caption="Cloudflare"
          kind="records"
          href="#/resources/records"
        />
        <Metric
          title="Certificati"
          count={counts.certs ?? '—'}
          caption={
            counts.routes == null
              ? 'Nginx Proxy Manager'
              : counts.routes + ' record proxy'
          }
          kind="certs"
          href="#/resources/certs"
        />
      </div>
      <div className="overview-grid catalog">
        <div className="catalog-stack">
          <section className="panel">
            <div className="line">
              <Link2 />
              <h2>Provider</h2>
              <a className="host-link" href="#/providers">
                Gestisci
              </a>
            </div>
            {data.providers?.map((p) => (
              <a key={p.kind} href="#/providers" className="summary-line">
                <strong>{providers[p.kind]}</strong>
                <ProviderState item={p} />
              </a>
            ))}
          </section>
          <section className="panel">
            <div className="line">
              <Boxes />
              <h2>Servizi</h2>
              <a href="#/services" className="host-link">
                Catalogo
              </a>
            </div>
            {services?.slice(0, 6).map((s) => (
              <a
                key={s.id}
                className="summary-line"
                href={'#/services/' + s.id}
              >
                <strong>{s.name}</strong>
                <Status value={serviceState(s)} />
              </a>
            ))}
            {services?.length === 0 && (
              <p>
                Nessun servizio registrato.{' '}
                <a className="host-link" href="#/services">
                  Aggiungi un servizio
                </a>
              </p>
            )}
          </section>
          <div className="panel">
            <AgentList address={agentAddress} />
          </div>
        </div>
        <section className="panel">
          <div className="line">
            <Activity />
            <h2>Attività recenti</h2>
            <a className="host-link" href="#/operations">
              Piani e job
            </a>
          </div>
          {activities?.slice(0, 10).map((e, i) => (
            <div className="summary-line" key={i}>
              <span>{e.message}</span>
              <small>{date(e.occurred_at)}</small>
            </div>
          ))}
          {activities?.length === 0 && <p>Nessuna attività registrata.</p>}
        </section>
      </div>
    </>
  )
}

export function Catalog({ page, kind, id, query, Inventory, agentAddress }) {
  const [data, set] = useState({}),
    [errors, fail] = useState([]),
    [version, reload] = useState(0),
    [busy, wait] = useState(false),
    [dialog, edit] = useState(null)
  const refresh = () => reload((v) => v + 1)
  const close = () => edit(null)
  const resources = page === 'resources'
  const dashboard = page === 'dashboard'
  const service = data.services?.find((s) => String(s.id) === id)
  const provider = data.providers?.find((p) => p.kind === source(kind))
  useEffect(() => {
    let active = true
    const next = {},
      problems = []
    const jobs = {}
    if (dashboard || resources || page === 'providers' || id)
      jobs.providers = providerList()
    if (page !== 'providers') jobs.services = list('services')
    if (lab && (page === 'providers' || id)) jobs.git = labGit()
    if (dashboard) {
      jobs.activities = list('activities')
      jobs.docker = list('docker')
    }
    wait(true)
    async function load() {
      await Promise.all(
        Object.entries(jobs).map(async ([key, promise]) => {
          try {
            next[key] = await promise
          } catch (e) {
            problems.push(e.message)
          }
        }),
      )
      if (resources && active) {
        const current = next.providers?.find((p) => p.kind === source(kind))
        if (
          current?.secret_id &&
          current.status === 'unknown' &&
          (!current.checked_at ||
            Date.now() - Date.parse(current.checked_at) >= 900000)
        ) {
          try {
            await syncProvider(current.kind)
            next.providers = await providerList()
          } catch (e) {
            problems.push(e.message)
          }
        }
      }
      if (resources || id)
        await Promise.all(
          (resources ? [kind] : Object.keys(titles)).map(async (k) => {
            if (
              next.providers?.find((p) => p.kind === source(k))?.status !==
              'ready'
            )
              return
            try {
              next[k] = await catalogResources(k)
            } catch (e) {
              problems.push(e.message)
            }
          }),
        )
      if (active) {
        set(next)
        fail(problems)
        wait(false)
      }
    }
    load()
    const timer = setInterval(refresh, dashboard ? 15000 : 60000)
    return () => {
      active = false
      clearInterval(timer)
    }
  }, [version])
  async function sync(p) {
    wait(true)
    try {
      await syncProvider(p.kind)
      refresh()
    } catch (e) {
      fail([e.message])
      wait(false)
    }
  }
  const title = dashboard
    ? 'Panoramica'
    : resources
      ? titles[kind]
      : page === 'providers'
        ? 'Provider'
        : id
          ? service?.name || 'Dettaglio servizio'
          : 'Servizi'
  return (
    <main className="wrap">
      <div className="heading">
        <div>
          <h1>{title}</h1>
          <p>
            {dashboard ? (
              'Infrastruttura, servizi e attività di Pilot.'
            ) : resources ? (
              providers[source(kind)]
            ) : lab && page === 'providers' ? (
              <>
                Cloudflare simulato con{' '}
                <a
                  className="host-link"
                  href="http://127.0.0.1:4100"
                  target="_blank"
                  rel="noreferrer"
                >
                  Lookalyke
                </a>
                {' · '}
                <a
                  className="host-link"
                  href="http://127.0.0.1:8181"
                  target="_blank"
                  rel="noreferrer"
                >
                  Nginx Proxy Manager di prova
                </a>
              </>
            ) : page === 'providers' ? (
              'Collega i provider e verifica gli inventari in sola lettura.'
            ) : id ? (
              <a className="host-link" href="#/services">
                Torna ai servizi
              </a>
            ) : (
              'Configura le destinazioni e pubblica i servizi esterni con DNS e proxy.'
            )}
          </p>
        </div>
        <div className="actions">
          {resources && provider && (
            <Button
              disabled={busy}
              onClick={() =>
                edit(
                  provider.writable && provider.status === 'ready'
                    ? { action: 'create' }
                    : { requirements: true },
                )
              }
            >
              <Plus />
              {createLabel[kind]}
            </Button>
          )}
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() =>
              resources && provider?.secret_id ? sync(provider) : refresh()
            }
          >
            <RefreshCw className={busy ? 'spin' : ''} />
            {resources && provider?.secret_id
              ? 'Verifica provider'
              : 'Aggiorna'}
          </Button>
          {page === 'services' && !id && (
            <Button onClick={() => edit({ service: {} })}>
              <Plus />
              Nuovo servizio
            </Button>
          )}
          {service && (
            <Button onClick={() => edit({ service })}>
              <Pencil />
              Modifica
            </Button>
          )}
        </div>
      </div>
      {errors.map((e, i) => (
        <Alert key={i} tone="danger">
          {e}
        </Alert>
      ))}
      {data.git &&
        (page === 'providers' || service?.domain === 'gitea.pilot.test') && (
          <section className="panel plan">
            <div className="plan-row">
              <h2>Gitea · Laboratorio</h2>
              <a
                className="host-link"
                href="http://127.0.0.1:8191/pilotlab/studio"
                target="_blank"
                rel="noreferrer"
              >
                pilotlab/studio ↗
              </a>
            </div>
            <p>
              {data.git.sha
                ? 'Push verificato via API · ' +
                  data.git.sha.slice(0, 12) +
                  ' · ' +
                  date(data.git.received_at)
                : 'In attesa di un push firmato'}
            </p>
            <p>
              HTTPS · {data.git.https ? 'Verificato' : 'Da verificare'} · Git
              SSH interno · {data.git.ssh ? 'Verificato' : 'Da verificare'}
            </p>
            <p>Il push di prova non avvia un deployment.</p>
          </section>
        )}
      {resources && kind === 'streams' && (
        <Alert tone="neutral">
          L’ascolto è interno al proxy. NPM non può vincolarlo a un IP
          specifico. Le pubblicazioni Docker dell’host restano invariate.
        </Alert>
      )}
      {dashboard ? (
        <Dashboard data={data} agentAddress={agentAddress} />
      ) : page === 'providers' ? (
        <div className="overview-grid catalog">
          {data.providers?.map((p) => (
            <section className="panel plan" key={p.kind}>
              <div className="plan-row">
                <h2>{providers[p.kind]}</h2>
                <ProviderState item={p} />
              </div>
              <p>
                {p.kind === 'npm'
                  ? p.endpoint || 'Pannello da configurare'
                  : p.ref || 'Nessun token associato'}
              </p>
              {p.zone && <p>Zona · {p.zone}</p>}
              {p.checked_at && <p>Ultimo controllo · {date(p.checked_at)}</p>}
              {p.status === 'unknown' && (
                <Alert tone="warning">
                  Dati assenti, scaduti o non verificabili. Controlla la
                  connessione e le credenziali.
                </Alert>
              )}
              {Object.keys(titles)
                .filter((k) => source(k) === p.kind)
                .map((k) => (
                  <a key={k} className="summary-line" href={'#/resources/' + k}>
                    {titles[k]}
                    <strong>{p.counts?.[k] ?? '—'}</strong>
                  </a>
                ))}
              <div className="actions">
                <Button
                  disabled={busy}
                  onClick={() => {
                    location.hash = '/settings/' + p.kind
                  }}
                >
                  {p.secret_id ? 'Configura' : 'Collega'}
                </Button>
                {p.secret_id && (
                  <>
                    <Button
                      variant="secondary"
                      disabled={busy}
                      onClick={() => sync(p)}
                    >
                      Verifica
                    </Button>
                    <Button
                      variant="ghost"
                      onClick={() => edit({ disconnect: p })}
                    >
                      Scollega
                    </Button>
                  </>
                )}
              </div>
            </section>
          ))}
        </div>
      ) : resources ? (
        <>
          {data[kind] ? (
            <Inventory
              kind={kind}
              initialQuery={query}
              rows={data[kind]}
              open={(resource) => edit({ resource })}
            />
          ) : (
            !busy && (
              <section className="panel plan">
                <h2>Inventario sconosciuto</h2>
                <p>
                  {provider?.secret_id
                    ? 'Verifica di nuovo il provider per consultare le risorse.'
                    : 'Collega il provider per leggere le risorse.'}
                </p>
                <a className="host-link" href="#/providers">
                  Gestisci provider
                </a>
              </section>
            )
          )}
        </>
      ) : !id ? (
        data.services && (
          <Inventory
            kind="services"
            rows={data.services}
            open={(s) => (location.hash = '/services/' + s.id)}
          />
        )
      ) : service ? (
        <div className="overview-grid catalog">
          <section className="panel plan">
            <div className="plan-row">
              <h2>{service.domain}</h2>
              <Status value={serviceState(service)} />
            </div>
            <p>{service.upstream}</p>
            <p>
              {service.tls ? 'TLS richiesto' : 'HTTP'} · WebSocket{' '}
              {service.websocket ? 'attivo' : 'disattivo'}
            </p>
            {service.docker_env_id ? (
              <>
                <a
                  className="host-link"
                  href={
                    '#/docker/container/' +
                    service.docker_env_id +
                    '/' +
                    service.docker_container_id
                  }
                >
                  {service.docker_name?.replace(/^\//, '')}
                </a>
                <a
                  className="host-link"
                  href={
                    '#/logs/' +
                    service.host_id +
                    '/' +
                    service.docker_container_id
                  }
                >
                  Log del container
                </a>
              </>
            ) : (
              <>
                <p>Destinazione esterna</p>
                <Button
                  variant="secondary"
                  onClick={() => edit({ publish: service.id })}
                >
                  Configura DNS e proxy
                </Button>
              </>
            )}
            <Button variant="ghost" onClick={() => edit({ remove: service })}>
              <Trash2 />
              Rimuovi dal catalogo
            </Button>
          </section>
          <section className="panel">
            <h2>Risorse associate</h2>
            {Object.keys(titles).flatMap((k) =>
              data.providers?.some(
                (p) => p.kind === source(k) && p.service_writable,
              ) && k !== 'certs'
                ? (data[k] || [])
                    .filter((r) => r.service_id === service.id)
                    .map((r) => (
                      <Button
                        variant="secondary"
                        key={k + r.key}
                        onClick={() =>
                          edit({
                            align: { kind: k, row: r, service: service.id },
                          })
                        }
                      >
                        Allinea {titles[k]} · {r.domain || r.name}
                      </Button>
                    ))
                : [],
            )}
            {Object.entries(titles).map(([k, label]) => (
              <a key={k} className="summary-line" href={'#/resources/' + k}>
                {label}
                <strong>
                  {data[k]?.filter((r) => r.service_id === service.id).length ??
                    'Sconosciuto'}
                </strong>
              </a>
            ))}
          </section>
        </div>
      ) : (
        !busy && <Alert tone="warning">Servizio non disponibile</Alert>
      )}
      {dialog?.requirements && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!v) close()
          }}
        >
          <DialogContent>
            <DialogTitle>{createLabel[kind]}</DialogTitle>
            <DialogDescription>
              {!provider?.secret_id
                ? 'Collega ' +
                  providers[source(kind)] +
                  ' per creare una risorsa statica.'
                : !provider.writable
                  ? 'Scritture statiche disabilitate per ' +
                    providers[source(kind)] +
                    '. Verifica PILOT_STATIC_WRITES e l’origine autorizzata del provider.'
                  : 'Aggiorna l’inventario prima di creare una risorsa.'}
            </DialogDescription>
            {provider?.secret_id && provider.writable ? (
              <Button
                onClick={() => {
                  close()
                  sync(provider)
                }}
              >
                Aggiorna inventario
              </Button>
            ) : (
              <a className="host-link" href="#/providers">
                Gestisci provider
              </a>
            )}
            <Button variant="ghost" onClick={close}>
              Chiudi
            </Button>
          </DialogContent>
        </Dialog>
      )}
      {dialog?.align && (
        <ServiceAlignment {...dialog.align} close={close} refresh={refresh} />
      )}
      {dialog?.publish && (
        <ServicePublication
          id={dialog.publish}
          close={close}
          refresh={refresh}
        />
      )}
      {dialog?.service && (
        <ServiceEditor item={dialog.service} close={close} refresh={refresh} />
      )}
      {dialog?.action === 'edit' && (
        <StaticEditor
          editing={{
            kind,
            desired: dialog.item.desired,
            revision: dialog.item.revision,
            writable: true,
          }}
          close={close}
          refresh={() => {
            location.hash = '/reconcile'
          }}
        />
      )}
      {dialog?.action && dialog.action !== 'edit' && (
        <ResourceMutation
          action={dialog.action}
          kind={kind}
          provider={provider}
          item={dialog.item}
          close={close}
          refresh={refresh}
        />
      )}
      {dialog?.resource && (
        <ResourceEditor
          kind={kind}
          item={dialog.resource}
          mutate={
            provider?.writable && dialog.resource.type === 'static'
              ? (action) => edit({ action, item: dialog.resource })
              : null
          }
          services={data.services || []}
          close={close}
          refresh={refresh}
        />
      )}
      {dialog?.remove && (
        <Confirm
          title="Rimuovere il servizio?"
          description="Pilot rimuove le associazioni locali. Le risorse sul provider e il container restano invariati."
          close={close}
          action="Rimuovi"
          run={async () => {
            await saveService(dialog.remove.id, null)
            location.hash = '/services'
          }}
        />
      )}
      {dialog?.disconnect && (
        <Confirm
          title="Scollegare il provider?"
          description="Pilot rimuove l’inventario e le associazioni locali del provider. Le risorse remote restano invariate."
          close={close}
          action="Scollega"
          run={async () => {
            await configureProvider(dialog.disconnect, null)
            refresh()
          }}
        />
      )}
    </main>
  )
}

const comparisonStates = {
  aligned: ['Allineata', 'success'],
  changed: ['Differenze', 'warning'],
  conflict: ['Conflitto', 'danger'],
  missing: ['Assente', 'danger'],
  unknown: ['Sconosciuta', 'neutral'],
}

export function Reconciliation() {
  const [reports, set] = useState([]),
    [busy, loading] = useState(true),
    [error, fail] = useState(''),
    [editing, edit] = useState(null)
  const [plan, preview] = useState(null),
    [notice, inform] = useState('')
  const [batch, setBatch] = useState(null)
  const [query, search] = useState('')
  const [status, filter] = useState('')
  const term = query.trim().toLowerCase()
  const counts = { '': 0 }
  const visible = reports.map((p) => {
    const items = p.items.filter((row) => {
      const item = row.desired
      if (
        term &&
        ![
          providers[p.kind],
          titles[row.kind],
          row.service,
          item.domain,
          item.name,
          item.path,
          item.listen,
          item.record_type,
          item.upstream,
          item.value,
          row.reason,
          ...row.changes.flatMap((c) => [c.field, c.actual, c.expected]),
        ]
          .join(' ')
          .toLowerCase()
          .includes(term)
      )
        return false
      counts['']++
      counts[row.status] = (counts[row.status] || 0) + 1
      return !status || row.status === status
    })
    return { ...p, items, total: p.items.length }
  })
  const changes = visible.flatMap((p) =>
    p.writable && p.ready
      ? p.items
          .filter(
            (row) =>
              !row.service && row.status === 'changed' && row.kind !== 'certs',
          )
          .map((row) => ({ row, revision: p.revision }))
      : [],
  )
  async function prepareAll() {
    loading(true)
    fail('')
    inform('')
    try {
      const plans = []
      for (const { row, revision } of changes) {
        const p = await planProvider(row.kind, row.desired.key, revision)
        if (p.writes === 1) plans.push(p)
      }
      if (plans.length) setBatch(plans)
      else await refresh(true)
    } catch (e) {
      fail(e.message)
    } finally {
      loading(false)
    }
  }
  async function applyAll() {
    let count = 0
    try {
      for (const plan of batch) {
        if (Date.parse(plan.expires_at) <= Date.now())
          throw Error('Anteprima scaduta.')
        const row = plan.comparison
        const report = (await comparison()).find(
          (x) => x.kind === source(row.kind),
        )
        if (!report?.ready || !report.writable)
          throw Error('Inventario non disponibile.')
        const now = await planProvider(
          row.kind,
          row.desired.key,
          report.revision,
        )
        if (
          now.writes !== 1 ||
          JSON.stringify(now.comparison) !== JSON.stringify(row) ||
          now.certificate !== plan.certificate
        )
          throw Error(
            'Le differenze sono cambiate. Prepara una nuova anteprima.',
          )
        await confirmProvider(now.id)
        count++
      }
      await refresh()
      inform(count + ' modifiche verificate.')
    } catch (e) {
      await refresh()
      fail(
        'Interrotto dopo ' +
          count +
          ' modifiche verificate su ' +
          batch.length +
          '. ' +
          e.message,
      )
    }
  }
  async function prepare(row, revision) {
    loading(true)
    fail('')
    inform('')
    try {
      const data = await planProvider(row.kind, row.desired.key, revision)
      if (data.writes === 0) {
        await refresh(true)
        inform('Risorsa già allineata. Nessuna scrittura.')
      } else preview(data)
    } catch (e) {
      fail(e.message)
    } finally {
      loading(false)
    }
  }
  async function refresh(sync = false) {
    loading(true)
    fail('')
    inform('')
    try {
      if (sync) {
        const checks = await Promise.allSettled(
          reports.map((p) => syncProvider(p.kind)),
        )
        const failed = checks.find((c) => c.status === 'rejected')
        if (failed) fail(failed.reason.message)
      }
      set(await comparison())
    } catch (e) {
      set([])
      fail(e.message)
    } finally {
      loading(false)
    }
  }
  useEffect(() => {
    refresh()
  }, [])
  return (
    <main className="wrap">
      <div className="heading">
        <div>
          <h1>Riconciliazione</h1>
          <p>
            Confronta l’inventario con le regole statiche e i servizi.{' '}
            {reports.some((p) => p.writable)
              ? 'Ogni scrittura sul provider richiede conferma.'
              : 'Le modifiche restano in Pilot.'}
          </p>
        </div>
        <div className="actions">
          {changes.length > 1 && (
            <Button disabled={busy} onClick={prepareAll}>
              Anteprima di gruppo ({changes.length})
            </Button>
          )}
          <a className="host-link" href="#/providers">
            Provider
          </a>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => refresh(true)}
          >
            <RefreshCw className={busy ? 'spin' : ''} />
            Verifica inventari
          </Button>
        </div>
      </div>
      <div className="catalog-stack catalog comparison-list">
        {error && <Alert tone="danger">{error}</Alert>}
        {notice && <Alert tone="success">{notice}</Alert>}
        {!busy && !error && !reports.length && (
          <section className="panel plan">
            <a className="host-link" href="#/providers">
              Collega un provider per iniziare
            </a>
          </section>
        )}
        {!!reports.length && (
          <div className="plan-row">
            <Input
              aria-label="Cerca nel confronto"
              placeholder="Cerca dominio, servizio o valore"
              value={query}
              onValueChange={search}
            />
            <Picker
              aria-label="Stato del confronto"
              value={status}
              onValueChange={filter}
              options={['', ...Object.keys(comparisonStates)].map((k) => [
                k,
                (k ? comparisonStates[k][0] : 'Tutti gli stati') +
                  ' (' +
                  (counts[k] || 0) +
                  ')',
              ])}
            />
            {(term || status) && (
              <Button
                variant="secondary"
                onClick={() => {
                  search('')
                  filter('')
                }}
              >
                Azzera filtri
              </Button>
            )}
          </div>
        )}
        {visible.map((p) => (
          <section className="panel plan" key={p.kind}>
            <div className="plan-row">
              <h2>{providers[p.kind]}</h2>
              <ProviderState item={{ status: p.ready ? 'ready' : 'unknown' }} />
            </div>
            {!p.ready && (
              <Alert tone="warning">
                Inventario non disponibile o scaduto. Verifica il provider prima
                di confrontare le risorse.
              </Alert>
            )}
            {!!p.total && !p.items.length && (
              <p>Nessuna risorsa corrisponde ai filtri.</p>
            )}
            {!p.total && (
              <p>
                Qui compaiono le risorse create manualmente in Pilot e quelle
                gestite dai servizi.
              </p>
            )}
            <div className="actions">
              {Object.keys(titles)
                .filter((k) => source(k) === p.kind)
                .map((k) => (
                  <a key={k} className="host-link" href={'#/resources/' + k}>
                    {titles[k]}
                  </a>
                ))}
            </div>
            {p.items.map((row) => {
              const item = row.desired
              const [label, tone] = comparisonStates[row.status]
              const editable =
                !row.service &&
                !['unknown', 'missing'].includes(row.status) &&
                (['routes', 'locations', 'redirects', 'streams'].includes(
                  row.kind,
                ) ||
                  ['A', 'AAAA', 'CNAME'].includes(item.record_type))
              return (
                <div key={row.kind + item.key} className="comparison-item">
                  <div className="plan-row">
                    <div>
                      <strong>
                        {item.domain || item.name}
                        {item.path}
                        {item.listen && ' · ' + item.listen}
                      </strong>
                      <p>
                        {item.record_type || titles[row.kind]} ·{' '}
                        {row.service || 'Statica'} ·{' '}
                        {item.upstream || item.value || 'Certificato associato'}
                      </p>
                    </div>
                    <div className="actions">
                      <Badge tone={tone}>{label}</Badge>
                      {p.writable &&
                        !row.service &&
                        row.status === 'changed' && (
                          <Button
                            size="sm"
                            disabled={busy}
                            onClick={() => prepare(row, p.revision)}
                          >
                            Anteprima
                          </Button>
                        )}
                      {editable && (
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={busy}
                          onClick={() =>
                            edit({
                              ...row,
                              revision: p.revision,
                              writable: p.writable,
                            })
                          }
                        >
                          <Pencil />
                          Modifica
                        </Button>
                      )}
                    </div>
                  </div>
                  {row.reason && <Alert tone="warning">{row.reason}</Alert>}
                  {!!row.changes.length && (
                    <div className="comparison-fields">
                      <strong>Campo</strong>
                      <strong>Osservato</strong>
                      <strong>Atteso</strong>
                      {row.changes.map((c) => (
                        <React.Fragment key={c.field}>
                          <span>{c.field}</span>
                          <span>{c.actual}</span>
                          <span>{c.expected}</span>
                        </React.Fragment>
                      ))}
                    </div>
                  )}
                </div>
              )
            })}
          </section>
        ))}
      </div>
      {batch && (
        <Editor
          title="Riconciliazione di gruppo"
          description="Le modifiche vengono applicate in ordine. Se un controllo fallisce, le modifiche già verificate restano attive."
          submitLabel={'Conferma ' + batch.length + ' modifiche'}
          close={() => setBatch(null)}
          save={applyAll}
        >
          {batch.map(({ id, comparison: r }) => (
            <section key={id}>
              <strong>
                {titles[r.kind]} · {r.desired.domain || r.desired.name}
                {r.desired.path}
              </strong>
              {r.changes.map((c) => (
                <p key={c.field}>
                  {c.field} · {c.actual} → {c.expected}
                </p>
              ))}
            </section>
          ))}
        </Editor>
      )}
      {plan && (
        <Editor
          title="Conferma modifica sul provider"
          submitLabel="Conferma e applica"
          description={
            providers[source(plan.comparison.kind)] +
            ' · ' +
            (plan.comparison.desired.domain || plan.comparison.desired.name) +
            ' · 1 scrittura'
          }
          close={() => preview(null)}
          save={async () => {
            try {
              await confirmProvider(plan.id)
              await refresh()
              inform('Modifica applicata e verificata.')
            } catch (e) {
              await refresh()
              fail(e.message)
            }
          }}
        >
          <p className="catalog-url">
            {plan.comparison.kind === 'streams'
              ? 'Container NPM · ' +
                plan.comparison.desired.listen +
                ' · ' +
                plan.comparison.desired.protocol
              : (plan.comparison.desired.domain ||
                  plan.comparison.desired.name) +
                (plan.comparison.desired.path || '')}{' '}
            →{' '}
            {plan.comparison.desired.upstream || plan.comparison.desired.value}
          </p>
          {plan.comparison.kind === 'streams' && (
            <p>
              Nessuna pubblicazione sull’host. SSH amministrativo invariato.
            </p>
          )}
          {plan.comparison.changes.map((c) => (
            <p className="catalog-url" key={c.field}>
              <strong>{c.field}</strong> · {c.actual} → {c.expected}
            </p>
          ))}
          {!!plan.certificate && <p>Certificato NPM #{plan.certificate}</p>}
          <p>Scadenza del piano · {date(plan.expires_at)}</p>
        </Editor>
      )}
      {editing && (
        <StaticEditor
          editing={editing}
          close={() => edit(null)}
          refresh={refresh}
        />
      )}
    </main>
  )
}

function StaticEditor({ editing, close, refresh }) {
  return (
    <Editor
      submitLabel="Salva configurazione"
      title="Modifica configurazione statica"
      description={
        'Salva il valore atteso per ' +
        (editing.desired.domain || editing.desired.name) +
        (editing.desired.path || '') +
        '. Apri Riconciliazione per verificare e applicare le differenze sul provider.'
      }
      close={close}
      save={async (form) => {
        await editExpected(
          editing.kind,
          editing.desired,
          editing.revision,
          form.get('value'),
          editing.writable && editing.kind === 'routes'
            ? form.has('tls')
            : undefined,
          editing.kind === 'redirects'
            ? {
                code: Number(form.get('code')),
                preserve: form.has('preserve'),
              }
            : editing.kind === 'streams'
              ? { listen: form.get('listen') }
              : {},
        )
        await refresh()
      }}
    >
      <FormField
        label={
          editing.kind === 'streams'
            ? 'Destinazione (host:porta)'
            : editing.kind !== 'records'
              ? 'Destinazione HTTP o HTTPS'
              : 'Valore ' + editing.desired.record_type
        }
      >
        <Input
          name="value"
          required
          defaultValue={editing.desired.upstream || editing.desired.value}
        />
      </FormField>
      {editing.kind === 'streams' && (
        <FormField label="Ascolto interno NPM (IP:porta)">
          <Input required name="listen" defaultValue={editing.desired.listen} />
        </FormField>
      )}
      {editing.kind === 'locations' && (
        <p>Le altre regole e le direttive personalizzate restano invariate.</p>
      )}
      {editing.kind === 'redirects' && (
        <>
          <FormField label="Codice HTTP">
            <Input
              name="code"
              required
              pattern="30[12378]"
              defaultValue={editing.desired.code}
            />
          </FormField>
          <label>
            <input
              type="checkbox"
              name="preserve"
              defaultChecked={editing.desired.preserve}
            />{' '}
            Mantieni percorso e query
          </label>
        </>
      )}
      {editing.writable && editing.kind === 'routes' && (
        <label>
          <input
            name="tls"
            type="checkbox"
            defaultChecked={editing.desired.tls}
          />{' '}
          TLS con certificato verificato
        </label>
      )}
    </Editor>
  )
}

function ServiceAlignment({ kind, row, service, close, refresh }) {
  const [plan, setPlan] = useState(null)
  return (
    <Editor
      title="Allinea al servizio"
      description={
        plan?.writes === 0
          ? 'La risorsa è già allineata.'
          : 'Pilot applica solo i valori definiti dal servizio.'
      }
      close={close}
      submitLabel={
        plan
          ? plan.writes
            ? 'Conferma sul provider'
            : 'Chiudi'
          : 'Prepara piano'
      }
      save={async () => {
        if (!plan) {
          setPlan(await planProvider(kind, row.key, row.revision, service))
          return false
        }
        if (plan.writes) {
          await confirmProvider(plan.id, service)
          refresh()
        }
      }}
    >
      <strong>{row.domain || row.name}</strong>
      {plan?.comparison.changes.map((c) => (
        <p key={c.field}>
          {c.field} · {c.actual} → {c.expected}
        </p>
      ))}
    </Editor>
  )
}
