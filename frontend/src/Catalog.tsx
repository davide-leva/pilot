import { applicableChanges, applyBatch } from './reconciliation.ts'
import { resourceProvider, providerNames as providers } from './providers.ts'
import type { Inventory } from './inventory'
import { tr, locale } from './i18n.ts'
import { ServiceWizard } from './ServiceWizard'
import { useDashboard, DashboardGrid, Customize } from './Dashboard'
import { proxyTabs } from './resources'
import React, { useEffect, useLayoutEffect, useState } from 'react'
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
  Timeline,
  Tabs,
} from '@avel/ui'
import {
  Activity,
  Boxes,
  Globe,
  Link2,
  Plus,
  RefreshCw,
  Pencil,
  Trash2,
  Wrench,
} from 'lucide-react'
import {
  monitorChange,
  list,
  containers,
  providerList,
  syncProvider,
  catalogResources,
  comparison,
  editExpected,
  planProvider,
  changeResource,
  adoptResource,
  confirmProvider,
  saveService,
  saveHealth,
  publishService,
} from './api'
import { MaintenanceDialog, maintenanceReasons } from './Monitoring'
import { Picker } from './Picker'
import { Metric, Status, Confirm, ServiceDependencies } from './Overview'
import { serviceState, serviceDependencies } from './operations'
import { labels, PublicationNotice, PublicationOutcome } from './Dialogs'
import { endpoint } from './dockerData'
import { HealthFields, ServiceHealth, healthValues } from './ServiceHealth'
import './catalog.css'

const titles = {
  ...proxyTabs,
  records: tr('DNS records'),
  certs: tr('Certificates'),
}

function ResourceTabs({ kind, children }) {
  if (!Object.hasOwn(proxyTabs, kind)) return children
  return (
    <Tabs
      className="proxy-tabs"
      label={tr('Proxy resources')}
      value={kind}
      onValueChange={(key) => {
        location.hash = '/resources/' + key
      }}
      items={Object.entries(proxyTabs).map(([id, label]) => ({
        id,
        label,
        content: kind === id ? children : null,
      }))}
    />
  )
}

const createLabel = {
  routes: tr('New Proxy'),
  records: tr('New DNS record'),
  redirects: tr('New redirect'),
  streams: tr('New stream'),
  certs: tr('New certificate'),
  locations: tr('New path'),
}

const date = (value) => new Date(value).toLocaleString(locale)
function ProviderState({ item }) {
  const ready = item.status === 'ready'
  return (
    <Badge
      dot
      tone={
        ready ? 'success' : item.status === 'unknown' ? 'warning' : 'neutral'
      }
    >
      {ready
        ? tr('Verified')
        : item.status === 'unknown'
          ? item.counts
            ? tr('Update available')
            : tr('Unknown')
          : tr('Setup required')}
    </Badge>
  )
}

export function Editor({
  title,
  description,
  close,
  save,
  children,
  disabled = false,
  submitLabel = tr('Save'),
  busyLabel = tr('Saving…'),
}: {
  title: React.ReactNode
  description: React.ReactNode
  close: () => void
  save: (form: FormData) => unknown
  children?: React.ReactNode
  disabled?: boolean
  submitLabel?: string
  busyLabel?: string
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
              {tr('Cancel')}
            </Button>
            <Button type="submit" disabled={busy || disabled}>
              {busy ? busyLabel : submitLabel}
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
            ? tr('DNS and verified proxies')
            : tr('Public service')}
        </DialogTitle>
        <DialogDescription>
          {tr('The service is saved in the catalog.')}{' '}
          {result?.published
            ? tr(
                'The resources created by Pilot are managed by the service. Pre-existing resources keep their source. DNS cache can take time to update.',
              )
            : tr(
                'Check the resources before confirming. If you close, you can resume from the detail of the service.',
              )}
        </DialogDescription>
        {busy && (
          <p role="status">
            {p
              ? tr('Publication and verification in progress…')
              : tr('Checking DNS and Nginx Proxy Manager…')}
          </p>
        )}
        {p && (
          <div className="plan">
            <strong>{p.domain}</strong>
            <p>
              Nginx Proxy Manager ·{' '}
              {result.published
                ? tr('Verified')
                : p.route_key
                  ? tr('Existing Proxy Verification')
                  : tr('Create Proxy')}
              <br />
              {p.upstream}
            </p>
            {p.paths?.map((r) => (
              <div key={r.path}>
                {r.path} → {r.upstream}
              </div>
            ))}
            <small>
              {p.tls ? 'HTTPS' : 'HTTP'}{' '}
              {p.issue_dns01
                ? tr('· New Let’s Encrypt certificate via DNS-01')
                : p.certificate
                  ? tr('· Certificate #') + p.certificate
                  : ''}{' '}
              · WebSocket {p.websocket ? tr('active') : tr('inactive')}
            </small>
            {p.records?.map((r) => (
              <p key={r.provider}>
                {providers[r.provider]} · {result.published ? tr('Verified') : r.key ? tr('Existing record check') : tr('Create record')}
                <br />
                {p.type} → {p.target} {tr('· DNS only')}
              </p>
            ))}
            {p.acme && <p>ACME DNS-01 · {p.acme.map((r) => providers[r.provider]).join(' + ')}</p>}
            {!result.published && (
              <Alert tone="warning">
                {tr('Proxy will make service accessible to those who reach')}{' '}
                {p.target}.{' '}
                {p.endpoint.startsWith('http:')
                  ? tr('The connection to the NPM panel uses HTTP.')
                  : ''}
              </Alert>
            )}
          </div>
        )}
        {error && <Alert tone="danger">{error}</Alert>}
        <footer>
          <Button variant="secondary" disabled={busy} onClick={close}>
            {tr('Close')}
          </Button>
          {error ? (
            <Button disabled={busy} onClick={() => retry((v) => v + 1)}>
              {tr('Recalculate preview')}
            </Button>
          ) : (
            p &&
            !result.published && (
              <Button disabled={busy} onClick={apply}>
                {tr('Confirm DNS and proxy')}
              </Button>
            )
          )}
        </footer>
      </DialogContent>
    </Dialog>
  )
}

export function useContainerTargets() {
  const [targets, set] = useState([]),
    [error, fail] = useState('')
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
            fail(tr('Partial inventory. Some hosts are not available.'))
        }
      })
      .catch((e) => {
        if (live) fail(e.message)
      })
    return () => {
      live = false
    }
  }, [])
  return { targets, error }
}

export function ServiceEditor({
  item,
  close,
  refresh,
  proxyIP,
  managedProxy,
}: {
  item: Partial<import('./inventory').Service>
  close: () => void
  refresh: () => void
  proxyIP: string
  managedProxy?: boolean
}) {
  const publishing = !item.id
  const [saved, setSaved] = useState(null)
  const { targets, error } = useContainerTargets()
  const [target, select] = useState(
    item.docker_env_id
      ? item.docker_env_id + ':' + item.docker_container_id
      : '',
  )
  const [upstream, change] = useState(item.upstream || '')
  const selected = targets.find((t) => t.key === target)
  async function save(form: FormData, options?: object) {
    const [env, id] = target.split(':')
    const result = await saveService(item.id, {
      name: form.get('name'),
      domain: form.get('domain'),
      upstream,
      tls: form.has('tls'),
      websocket: form.has('websocket'),
      ...options,
      ...(target
        ? { docker_env_id: Number(env), docker_container_id: id }
        : {}),
    })
    if (publishing) return result
    refresh()
  }
  if (saved) return <PublicationOutcome result={saved} close={close} />
  const disabled = !!target && !selected
  const fields = (
    <>
      <FormField label={tr('Name')}>
        <Input name="name" required maxLength={120} defaultValue={item.name} />
      </FormField>
      <FormField label={tr('Domain')}>
        <Input
          name="domain"
          required
          placeholder="app.example.com"
          readOnly={!!managedProxy}
          defaultValue={item.domain}
        />
      </FormField>
      <FormField label={tr('Origin')}>
        <Picker
          aria-label={tr('Origin')}
          options={[
            ['', tr('External destination')],
            ...(target && !selected
              ? [[target, item.docker_name || tr('Associated container')]]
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
          {tr('Container not available. Select another origin to replace it.')}
        </p>
      )}
      {error && <Alert tone="warning">{error}</Alert>}
      <FormField label={tr('Destination')}>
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
        {tr('TLS required')}
      </label>
      <small>
        {tr(
          'Pilot reuses a valid certificate. If it is missing, it requires Let’s Encrypt through DNS-01 and installs it on NPM. Verification may take a few minutes.',
        )}
      </small>
      <label>
        <input
          type="checkbox"
          name="websocket"
          defaultChecked={item.websocket}
        />{' '}
        WebSocket
      </label>
    </>
  )
  if (publishing)
    return (
      <ServiceWizard
        notice={<PublicationNotice proxyIP={proxyIP} />}
        save={save}
        close={close}
        disabled={disabled || !proxyIP}
        complete={(result) => {
          setSaved(result)
          refresh()
        }}
      >
        {fields}
      </ServiceWizard>
    )
  return (
    <Editor
      title={item.id ? tr('Change of service') : tr('New service')}
      description={tr(
        'Pilot automatically updates the NPM proxy associated with the service, if operated by Pilot.',
      )}
      submitLabel={managedProxy ? tr('Save and update proxy') : tr('Save')}
      save={save}
      close={close}
      disabled={disabled}
    >
      {fields}
    </Editor>
  )
}

const resourceFields = {
  domain: tr('Domain'),
  name: tr('DNS name'),
  value: tr('Value'),
  ttl: tr('TTL in seconds, 1 per automatic'),
  path: tr('Path'),
  upstream: tr('Destination'),
  listen: tr('Address and port'),
  tls: 'TLS',
  proxied: 'Proxy Cloudflare',
  websocket: 'WebSocket',
  preserve: tr('Keep track'),
  protocol: tr('Protocol'),
  record_type: tr('Type'),
  code: tr('HTTP code'),
  expires_at: tr('Expiration'),
  enabled: tr('Active'),
  key: tr('Identifier'),
}

function ResourceMutation({ kind, provider, action, item, close, refresh }) {
  const [plan, review] = useState(null)
  const [record, choose] = useState('A')
  const [proto, protocol] = useState('tcp')
  const [code, redirect] = useState('301')
  const verb = {
    create: tr('Create'),
    delete: tr('Delete'),
    renew: tr('Renew'),
    migrate: tr('Migrate'),
  }[action]
  const resource = {
    routes: 'proxy',
    redirects: 'redirect',
    certs: tr('certificate'),
    records: tr('DNS record'),
    locations: tr('path'),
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
        revision: item?.revision ?? provider.revision,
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
          defaultValue={name === 'ttl' ? (provider.kind === 'technitium' ? '300' : '1') : undefined}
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
          ? tr("Check the provider's data. The plan expires in five minutes.")
          : action === 'migrate'
            ? tr(
                'Pilot prepares a new DNS-01 certificate or reuses the one already issued by Pilot for the domain.',
              )
            : action === 'create'
              ? tr(
                  'The resource will be static. You can change it or delete it from Resources.',
                )
              : tr('Pilot rechecks the dependencies before proceeding.')
      }
      busyLabel={
        plan && kind === 'certs' && action !== 'delete'
          ? tr('DNS-01 verification and installation in progress…')
          : undefined
      }
      submitLabel={plan ? tr('Confirm on provider') : tr('Prepare plan')}
      save={save}
      close={close}
    >
      {!!plan?.dns_targets?.length && (
        <p>{kind === 'records' ? 'Domain' : 'ACME DNS-01'} · {plan.dns_targets.map((t) => providers[t.provider]).join(' + ')}</p>
      )}
      {plan || item ? (
        <dl>
          {Object.entries(plan?.item || item)
            .filter(([k, v]) => fields[k] && v !== '')
            .map(([k, v]) => (
              <div key={k}>
                <dt>{fields[k]}</dt>
                <dd>
                  {typeof v === 'boolean'
                    ? v
                      ? tr('Yes')
                      : tr('No')
                    : String(v)}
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
                aria-label={tr('DNS type')}
                value={record}
                onValueChange={choose}
                options={['A', 'AAAA', 'CNAME'].map((x) => [x, x])}
              />
              {field('value')}
              {field('ttl')}
              {provider.kind === 'cloudflare' && flag('proxied')}
            </>
          ) : kind === 'streams' ? (
            <>
              {field('listen', '0.0.0.0:2222')}
              <small>
                {tr(
                  'Listening requires the NPM inventory feed. Use 0.0.0.0 and the internal port.',
                )}
              </small>
              <Picker
                aria-label={tr('Protocol')}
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
              <small>
                {tr('Use the domain of a static proxy created in Pilot.')}
              </small>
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
                aria-label={tr('HTTP code')}
                value={code}
                onValueChange={redirect}
                options={['301', '302', '303', '307', '308'].map((x) => [x, x])}
              />
              {flag('preserve')}
            </>
          )}
        </>
      )}
      {plan?.migration && (
        <section>
          <p>
            {tr(
              'The original certificate remains in NPM. Pilot only changes the certificate of proxy listed for migration, keeping their origin.',
            )}
          </p>
          <details open>
            <summary>
              {tr('Proxy to update ·')} {plan.migration.routes.length}
            </summary>
            <ul>
              {plan.migration.routes.map((key) => (
                <li key={key}>{key}</li>
              ))}
            </ul>
          </details>
          {!!plan.migration.skipped.length && (
            <details open>
              <summary>
                {tr('Proxy excluded ·')} {plan.migration.skipped.length}
              </summary>
              <p>
                {tr(
                  'Uncovered domain, shared proxy, disabled or with custom guidelines.',
                )}
              </p>
              <ul>
                {plan.migration.skipped.map((key) => (
                  <li key={key}>{key}</li>
                ))}
              </ul>
            </details>
          )}
          <p>
            {tr(
              'Redirect, stream and other uses of the original certificate remain unchanged.',
            )}
          </p>
        </section>
      )}
      {kind === 'certs' && action !== 'delete' && (
        <label>
          <input type="checkbox" required />{' '}
          {tr(
            'I authorize the request to Let’s Encrypt via Pilot with DNS-01 and accept the terms of the service. Pilot will install the certificate in NPM and renew it automatically.',
          )}
        </label>
      )}
      {action === 'delete' && (
        <Alert tone="danger">
          {tr(
            'The removal on the provider can stop traffic and is irreversible.',
          )}
        </Alert>
      )}
    </Editor>
  )
}

function resourceName(item) {
  return (item.domain || item.name || item.listen) + (item.path || '')
}

function ResourceEditor({
  kind,
  item,
  services,
  close,
  mutate,
  canDelete,
  adopt,
}) {
  const service = services.find((s) => s.id === item.service_id)
  const isStatic = item.type === 'static'
  const name = resourceName(item)
  const description =
    kind === 'certs' && item.dns01
      ? tr(
          'Issued by Pilot through DNS-01. Automatic active renewal.',
        )
      : item.migrated_to
        ? tr(
            'Original preserved in NPM. The DNS-01 renewal concerns the certificate #',
          ) +
          item.migrated_to +
          tr('. You can resume migration for the other compatible proxies.')
        : isStatic && kind === 'certs'
          ? tr(
              'Static certificate. Renewal remains on the provider until it migrates to DNS-01.',
            )
          : isStatic
            ? tr(
                'Pilot keeps the reference configuration. Changes on the provider require confirmation.',
              )
            : kind === 'records' && item.custom
              ? tr('Read-only')
            : item.type === 'managed'
              ? tr('This resource follows the configuration of the service.')
              : tr(
                  'This resource is managed on the provider. You can import it to Pilot as a static resource.',
                )
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v) close()
      }}
    >
      <DialogContent>
        <DialogTitle>{kind === 'records' && providers[item.provider] + ' · '}{name}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
        <Badge className={'origin ' + item.type}>
          {labels[item.type]}
          {!mutate && !adopt && ' ' + tr('· Read-only')}
        </Badge>
        <dl className="resource-facts">
          {Object.entries(item)
            .filter(
              ([k, v]) =>
                resourceFields[k] &&
                v != null &&
                v !== '' &&
                (k !== 'key' || kind === 'certs') &&
                (k !== 'websocket' || kind === 'routes') &&
                (k !== 'tls' || !['records', 'certs'].includes(kind)),
            )
            .map(([k, v]) => (
              <div key={k}>
                <dt>{resourceFields[k]}</dt>
                <dd>
                  {typeof v === 'boolean'
                    ? v
                      ? tr('Yes')
                      : tr('No')
                    : String(v)}
                </dd>
              </div>
            ))}
        </dl>
        {item.type === 'managed' && item.service_id && (
          <a className="host-link" href={'#/services/' + item.service_id}>
            {tr('Open service ·')} {service?.name || item.service_id}
          </a>
        )}
        {adopt && (
          <Button onClick={adopt}>
            <Link2 />
            {tr('Take management')}
          </Button>
        )}
        {isStatic && mutate && (
          <div className="actions">
            {kind === 'certs' ? (
              item.dns01 ? (
                <Button onClick={() => mutate('renew')}>
                  {tr('Renew certificate')}
                </Button>
              ) : (
                <Button onClick={() => mutate('migrate')}>
                  {item.migrated_to
                    ? tr('Resume migration')
                    : tr('Migrate to DNS-01')}
                </Button>
              )
            ) : kind !== 'records' ||
              ['A', 'AAAA', 'CNAME'].includes(item.record_type) ? (
              <Button onClick={() => mutate('edit')}>
                <Pencil />
                {tr('Edit')}
              </Button>
            ) : null}
            {canDelete && (
              <Button variant="secondary" onClick={() => mutate('delete')}>
                <Trash2 />
                {tr('Delete on the provider')}
              </Button>
            )}
          </div>
        )}
        <Button variant="ghost" onClick={close}>
          {tr('Close')}
        </Button>
      </DialogContent>
    </Dialog>
  )
}

function Dashboard({ layout, data }) {
  const { services } = data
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
  const dnsProviders = (data.providers || []).filter((p) => p.kind !== 'npm' && p.counts?.records != null)
  if (dnsProviders.length) counts.records = dnsProviders.reduce((sum, p) => sum + p.counts.records, 0)
  return (
    <DashboardGrid
      layout={layout}
      data={data}
      counts={counts}
      existing={{
        services: (services) => (
          <Metric
            title={tr('Services')}
            count={services?.length ?? '—'}
            caption={tr('In the catalog')}
            kind="routes"
            href="#/services"
          />
        ),
        hosts: (docker) => {
          const online = docker?.filter((h) => h.stats?.reachable)
          return (
            <Metric
              title={tr('Docker hosts')}
              count={docker ? online.length + ' / ' + docker.length : '—'}
              containers={
                online?.reduce((n, h) => n + h.stats.num_containers, 0) || 0
              }
              caption={tr('Reachable')}
              kind="docker"
              href="#/docker"
            />
          )
        },
        dns: (records, filtered) => (
          <Metric
            title={tr('DNS records')}
            count={(filtered ? records?.length : counts.records) ?? '—'}
            caption={dnsProviders.map((p) => providers[p.kind]).join(' + ') || 'DNS'}
            kind="records"
            href="#/resources/records"
          />
        ),
        certs: (certs, filtered) => (
          <Metric
            title={tr('Certificates')}
            count={(filtered ? certs?.length : counts.certs) ?? '—'}
            caption={
              filtered || counts.routes == null
                ? 'Nginx Proxy Manager'
                : counts.routes + ' record proxy'
            }
            kind="certs"
            href="#/resources/certs"
          />
        ),
        providers: (visible) => (
          <section className="panel">
            <div className="line">
              <Link2 />
              <h2>{tr('Provider')}</h2>
              <a className="host-link" href="#/settings">
                {tr('Manage')}
              </a>
            </div>
            {visible?.map((p) => (
              <a
                key={p.kind}
                href={'#/settings/' + p.kind}
                className="summary-line"
              >
                <strong>{providers[p.kind]}</strong>
                <ProviderState item={p} />
              </a>
            ))}
          </section>
        ),
        catalog: (visible) => (
          <section className="panel">
            <div className="line">
              <Boxes />
              <h2>{tr('Services')}</h2>
              <a href="#/services" className="host-link">
                {tr('Catalog')}
              </a>
            </div>
            {visible?.map((s) => (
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
                {tr('No registered service.')}{' '}
                <a className="host-link" href="#/services">
                  {tr('Add a service')}
                </a>
              </p>
            )}
          </section>
        ),
        activity: (activities) => (
          <section className="panel">
            <div className="line">
              <Activity />
              <h2>{tr('Recent activities')}</h2>
              <a className="host-link" href="#/operations">
                {tr('Activity')}
              </a>
            </div>
            {activities?.length > 0 && (
              <Timeline
                label={tr('Recent activities')}
                items={activities.slice(0, 10).map((e, i) => ({
                  id: String(e.id ?? i),
                  title: e.message,
                  time: date(e.occurred_at),
                  dateTime: e.occurred_at,
                  tone: 'info',
                }))}
              />
            )}
            {activities?.length === 0 && <p>{tr('No registered activity.')}</p>}
          </section>
        ),
      }}
    />
  )
}

function removalDescription(service) {
  const names = {
    records: tr('DNS record'),
    routes: tr('the NPM Proxy'),
  }
  const resources = (service.managed_resources || [])
    .map((kind, i) => kind === 'records' && service.dns_providers?.[i]
      ? names.records + ' ' + providers[service.dns_providers[i]]
      : names[kind])
    .filter(Boolean)
  const impact = resources.length
    ? tr('Pilot will also eliminate') +
      ' ' +
      resources.join(' ' + tr('and') + ' ') +
      tr('. The service will no longer be reachable at this domain.')
    : tr('Pilot will only remove the item from the catalog.')
  return (
    service.domain +
    ' · ' +
    impact +
    (' ' +
      tr(
        'The container, certificates and external resources will remain unchanged.',
      ))
  )
}

function ProxyDestination({ service, routes, provider }) {
  const route = routes?.find(
    (r) => r.service_id === service.id && r.domain === service.domain,
  )
  if (provider?.status !== 'ready' || !route?.upstream) return null
  try {
    // Normalize default ports and the trailing slash before comparing.
    if (new URL(route.upstream).href === new URL(service.upstream).href)
      return null
  } catch {
    return null
  }
  return (
    <Alert tone="warning">
      {tr('NPM still forwards requests to')} <strong>{route.upstream}</strong>
      {tr('. The destination saved in Pilot is')}{' '}
      <strong>{service.upstream}</strong>.{' '}
      {tr('Open Edit and save to update the proxy.')}
    </Alert>
  )
}

export function Catalog({ page, kind, id, query, Inventory, proxyIP }) {
  const [data, set] = useState<Inventory>({}),
    [errors, fail] = useState([]),
    [version, reload] = useState(0),
    [busy, wait] = useState(false),
    [dialog, edit] = useState(null),
    [notice, notify] = useState('')
  const refresh = () => reload((v) => v + 1)
  const close = () => edit(null)
  const resources = page === 'resources'
  const dashboard = page === 'dashboard'
  const layout = useDashboard(dashboard)
  const service = data.services?.find((s) => String(s.id) === id)
  const source = (k) => resourceProvider(k, data.providers)
  const selectedProvider = dialog?.resource?.provider ?? dialog?.item?.provider ?? dialog?.adopt?.provider
  const provider = data.providers?.find((p) => p.kind === (selectedProvider ?? source(kind)))
  const dnsProviders = data.providers?.filter((p) => p.kind !== 'npm' && p.secret_id) ?? []
  // Keep the tab bar mounted for keyboard navigation. Dialogs and notices
  // belong to a single resource type, including on browser back/forward.
  useLayoutEffect(() => {
    if (!resources) return
    edit(null)
    notify('')
    fail([])
    wait(true)
  }, [resources, kind])
  useEffect(() => {
    let active = true
    const next: Inventory = {},
      problems = []
    const jobs: Record<string, Promise<unknown>> = {}
    if (dashboard || resources || id) jobs.providers = providerList()
    jobs.services = list('services')
    if (dashboard) {
      jobs.activities = list('activities')
      jobs.docker = list('docker')
    }
    wait(true)
    let timer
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
      const target = id && next.services?.find((s) => String(s.id) === id)
      async function loadTarget() {
        if (!target?.docker_env_id) return
        try {
          next.docker = await list('docker')
          const host = next.docker.find((h) => h.id === target.docker_env_id)
          if (host?.stats?.reachable) host.containers = await containers(host)
        } catch (e) {
          problems.push(e.message)
        }
      }
      if (resources || id)
        await Promise.all([
          loadTarget(),
          ...(resources ? [kind] : Object.keys(titles)).map(async (k) => {
            if (k === 'records') {
              if (!next.providers?.some((p) => p.kind !== 'npm' && p.counts?.records != null)) return
              try {
                next[k] = await catalogResources(k, true)
              } catch (e) {
                problems.push(e.message)
              }
              return
            }
            const current = next.providers?.find((p) => p.kind === resourceProvider(k, next.providers))
            const cached =
              current?.status === 'unknown' && current.counts?.[k] != null
            if (current?.status !== 'ready' && !cached) return
            try {
              next[k] = await catalogResources(k, cached)
            } catch (e) {
              problems.push(e.message)
            }
          }),
        ])
      if (active) {
        set(next)
        fail(problems)
        wait(false)
        const recovering = next.providers?.some(
          (p) =>
            p.status === 'unknown' && (!resources || (kind === 'records' && p.kind !== 'npm') || p.kind === resourceProvider(kind, next.providers)),
        )
        timer = setTimeout(
          refresh,
          id
            ? 5000
            : recovering
              ? 10000
              : dashboard || page === 'services'
                ? 15000
                : 60000,
        )
      }
    }
    load()
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [version, kind])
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
    ? tr('Overview')
    : resources
      ? Object.hasOwn(proxyTabs, kind)
        ? 'Proxy'
        : titles[kind]
      : id
        ? service?.name || tr('Detail of service')
        : tr('Services')
  return (
    <main className="wrap">
      <div className="heading">
        <div>
          <h1>{title}</h1>
          <p>
            {dashboard ? (
              tr('Infrastructure, services and activities of Pilot.')
            ) : resources ? (
              kind === 'records' ? dnsProviders.map((p) => providers[p.kind]).join(' + ') : providers[source(kind)]
            ) : id ? (
              <a className="host-link" href="#/services">
                {tr('Back to services')}
              </a>
            ) : (
              tr('Pilot creates the NPM Proxy and the DNS.')
            )}
          </p>
        </div>
        <div className="actions">
          {dashboard && <Customize layout={layout} />}
          {resources && provider && (
            <Button
              disabled={
                busy || (provider.status === 'unknown' && !!provider.counts)
              }
              onClick={() =>
                edit(
                  (provider.writable || (kind === 'certs' && provider.dns01)) &&
                    provider.status === 'ready'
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
              ? tr('Verify provider')
              : tr('Refresh')}
          </Button>
          {page === 'services' && !id && (
            <Button onClick={() => edit({ service: {} })}>
              <Plus />
              {tr('New service')}
            </Button>
          )}
          {service && (
            <Button onClick={() => edit({ service })}>
              <Pencil />
              {tr('Edit')}
            </Button>
          )}
        </div>
      </div>
      {resources && notice && <Alert tone="success">{notice}</Alert>}
      {errors.map((e, i) => (
        <Alert key={i} tone="danger">
          {e}
        </Alert>
      ))}
      {(resources || id || dashboard) &&
        data.providers
          ?.filter(
            (p) =>
              p.status === 'unknown' &&
              p.counts &&
              (!resources || (kind === 'records' && p.kind !== 'npm') || p.kind === source(kind)),
          )
          .map((p) => (
            <Alert key={p.kind} tone="warning">
              {tr(
                '{provider} · Last available data from {date}. Inventory is read-only. Pilot will retry automatically.',
                { provider: providers[p.kind], date: date(p.checked_at) },
              )}
            </Alert>
          ))}
      {dashboard ? (
        <Dashboard layout={layout} data={data} />
      ) : resources ? (
        <ResourceTabs kind={kind}>
          {kind === 'streams' && (
            <Alert tone="info">
              {tr(
                'Listening is within the proxy. NPM cannot bind it to a specific IP. Host Docker publications remain unchanged.',
              )}
            </Alert>
          )}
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
                <h2>{tr('Unknown inventory')}</h2>
                <p>
                  {provider?.secret_id
                    ? tr('Pilot automatically tries to read the provider.')
                    : tr('Connect the provider to read the resources.')}
                </p>
                <a className="host-link" href={'#/settings/' + source(kind)}>
                  {tr('Manage providers')}
                </a>
              </section>
            )
          )}
        </ResourceTabs>
      ) : !id ? (
        data.services && (
          <Inventory
            kind="services"
            rows={data.services}
            open={(s) => (location.hash = '/services/' + s.id)}
          />
        )
      ) : service ? (
        <div className="catalog">
          <div className="service-intro panel">
            <div className="line">
              <a
                className="host-link"
                href={(service.tls ? 'https://' : 'http://') + service.domain}
                target="_blank"
                rel="noreferrer"
              >
                <Globe aria-hidden="true" />
                {service.domain}
              </a>
              <Status value={serviceState(service)} />
            </div>
            <div className="actions">
              <Button
                variant="secondary"
                onClick={() => edit({ maintenance: service })}
              >
                <Wrench />
                {service.maintenance_manual
                  ? tr('End maintenance')
                  : tr('Enable maintenance')}
              </Button>
              <Button
                variant="secondary"
                onClick={() => edit({ publish: service.id })}
              >
                {tr('Configure DNS and Proxy')}
              </Button>
              <Button variant="ghost" onClick={() => edit({ remove: service })}>
                <Trash2 />
                {tr('Remove service')}
              </Button>
            </div>
          </div>
          {(service.maintenance ||
            (service.maintenance_page &&
              service.maintenance_page !== 'off')) && (
            <Alert tone="warning">
              {service.maintenance_manual && (
                <>
                  {tr('Manual maintenance up to')}{' '}
                  {date(service.maintenance_until)}.{' '}
                </>
              )}
              {service.maintenance_auto && (
                <>
                  {tr('Automatic maintenance ·')}{' '}
                  {maintenanceReasons[service.maintenance_auto]}.{' '}
                </>
              )}
              {service.maintenance_page === 'error'
                ? tr(
                    'Change of the unconfirmed proxy. Pilot will automatically try again.',
                  )
                : !service.maintenance_managed
                  ? tr('Just monitoring.')
                  : service.maintenance_page === 'on' && service.maintenance
                    ? tr('Active maintenance page.')
                    : tr('Updating the current proxy.')}
            </Alert>
          )}
          <ProxyDestination
            service={service}
            routes={data.routes}
            provider={data.providers?.find((p) => p.kind === 'npm')}
          />
          <ServiceDependencies
            checks={
              <ServiceHealth
                service={service}
                configure={() => edit({ health: service })}
              />
            }
            service={service}
            rows={serviceDependencies(service, data, proxyIP)}
            hosts={data.docker}
          >
            {service.paths?.map((r) => (
              <div className="summary-line" key={r.path}>
                {tr('Path')} {r.path} → {r.upstream}
              </div>
            ))}
            {service.docker_env_id && (
              <a
                className="summary-line host-link"
                href={
                  '#/logs/' +
                  service.host_id +
                  '/' +
                  service.docker_container_id
                }
              >
                {tr('Container log')}
              </a>
            )}
            {Object.keys(titles).flatMap((k) =>
              data.providers?.some(
                (p) =>
                  p.kind === source(k) &&
                  p.status === 'ready' &&
                  p.service_writable,
              ) && k !== 'certs'
                ? (data[k] || [])
                    .filter((r) => r.service_id === service.id && data.providers?.some(
                      (p) => p.kind === r.provider && p.status === 'ready' && p.service_writable,
                    ))
                    .map((r) => (
                      <Button
                        variant="secondary"
                        key={k + r.provider + r.key}
                        onClick={() =>
                          edit({
                            align: { kind: k, row: r, service: service.id },
                          })
                        }
                      >
                        {tr('Align')} {titles[k]} · {providers[r.provider]} · {r.domain || r.name}
                      </Button>
                    ))
                : [],
            )}
          </ServiceDependencies>
          <details className="panel service-resources">
            <summary>
              <span className="service-card-title">
                <Boxes aria-hidden="true" />
                {tr('Associated Resources')}
              </span>
            </summary>
            {Object.entries(titles).map(([k, label]) => (
              <a key={k} className="summary-line" href={'#/resources/' + k}>
                {label}
                <strong>
                  {data[k]?.filter((r) => r.service_id === service.id).length ??
                    tr('Unknown')}
                </strong>
              </a>
            ))}
          </details>
        </div>
      ) : (
        !busy && <Alert tone="warning">{tr('Service not available')}</Alert>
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
                ? tr('Connect') +
                  ' ' +
                  providers[source(kind)] +
                  (' ' + tr('to create a static resource.'))
                : !provider.writable
                  ? tr('Check provider data')
                  : tr('Upgrade inventory before creating a resource.')}
            </DialogDescription>
            {provider?.secret_id && provider.writable ? (
              <Button
                onClick={() => {
                  close()
                  sync(provider)
                }}
              >
                {tr('Refresh inventory')}
              </Button>
            ) : (
              <a className="host-link" href={'#/settings/' + source(kind)}>
                {tr('Manage providers')}
              </a>
            )}
            <Button variant="ghost" onClick={close}>
              {tr('Close')}
            </Button>
          </DialogContent>
        </Dialog>
      )}
      {dialog?.align && (
        <ServiceAlignment {...dialog.align} close={close} refresh={refresh} />
      )}
      {dialog?.maintenance && (
        <MaintenanceDialog
          service={dialog.maintenance}
          close={close}
          apply={async (values) => {
            try {
              await monitorChange({
                ...values,
                revision: dialog.maintenance.monitor_revision,
              })
            } finally {
              refresh()
            }
          }}
        />
      )}
      {dialog?.health && (
        <Editor
          title={tr('Checks for availability')}
          description={
            dialog.health.domain +
            (' ' +
              tr(
                '· Pilot runs GET on the domain and destination without credentials and without following redirections.',
              ))
          }
          close={close}
          submitLabel={tr('Save checks')}
          save={async (form) => {
            await saveHealth(dialog.health, healthValues(form))
            refresh()
          }}
        >
          <HealthFields
            config={dialog.health.health_config}
            upstream={dialog.health.upstream}
          />
        </Editor>
      )}
      {dialog?.publish && (
        <ServicePublication
          id={dialog.publish}
          close={close}
          refresh={refresh}
        />
      )}
      {dialog?.service && (
        <ServiceEditor
          proxyIP={proxyIP}
          item={dialog.service}
          managedProxy={
            !!dialog.service.id &&
            data.routes?.some(
              (r) =>
                r.service_id === dialog.service.id &&
                r.domain === dialog.service.domain,
            )
          }
          close={close}
          refresh={refresh}
        />
      )}
      {dialog?.action === 'edit' && (
        <StaticEditor
          editing={{
            kind,
            desired: dialog.item.desired,
            revision: dialog.item.revision,
            writable: provider?.writable,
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
          refresh={() => {
            notify(
              dialog.action === 'migrate'
                ? tr(
                    'DNS-01 migration completed. Automatic renewal is active on the new certificate.',
                  )
                : '',
            )
            refresh()
          }}
        />
      )}
      {dialog?.resource && (
        <ResourceEditor
          kind={kind}
          item={dialog.resource}
          adopt={
            provider?.status === 'ready' && (kind !== 'records' || provider.domain_scope) && dialog.resource.type === 'external' &&
            !(provider.kind === 'technitium' && dialog.resource.custom)
              ? () => edit({ adopt: dialog.resource })
              : null
          }
          canDelete={provider?.writable}
          mutate={
            provider?.status === 'ready' && (kind !== 'records' || provider.domain_scope) &&
            (provider.writable ||
              (kind === 'certs'
                ? provider.dns01
                : kind !== 'records' ||
                  ['A', 'AAAA', 'CNAME'].includes(
                    dialog.resource.record_type,
                  ))) &&
            dialog.resource.type === 'static'
              ? (action) => edit({ action, item: dialog.resource })
              : null
          }
          services={data.services || []}
          close={close}
        />
      )}
      {dialog?.adopt && (
        <Confirm
          title={tr('Take the resource in management?')}
          description={tr(
            'Pilot will check the configuration on the provider and save it as a static reference.',
          )}
          action={tr('Confirm takeover')}
          close={close}
          run={async () => {
            await adoptResource(kind, dialog.adopt)
            notify(
              resourceName(dialog.adopt) +
                (' ' + tr('· Resource taken in management as static.')),
            )
            refresh()
          }}
        >
          <strong>{resourceName(dialog.adopt)}</strong>
          <p className="catalog-url">
            {dialog.adopt.record_type || titles[kind]} · {dialog.adopt.key}
          </p>
          <p>
            {providers[provider.kind]} {tr('· External → Static')}
          </p>
          <p>
            {kind === 'certs'
              ? tr(
                  'The certificate and the proxies remain unchanged. The DNS-01 renewal requires a separate confirmation.',
                )
              : tr(
                  'No changes to the provider. Writing permissions remain unchanged.',
                )}
          </p>
        </Confirm>
      )}
      {dialog?.remove && (
        <Confirm
          title={tr('Remove the service?')}
          description={removalDescription(service || dialog.remove)}
          close={close}
          action={tr('Remove')}
          run={async () => {
            try {
              await saveService(dialog.remove.id, null)
              location.hash = '/services'
            } catch (e) {
              refresh()
              throw e
            }
          }}
        />
      )}
    </main>
  )
}

const comparisonStates = {
  aligned: [tr('Aligned'), 'success'],
  changed: [tr('Differences'), 'warning'],
  conflict: [tr('Conflict'), 'danger'],
  missing: [tr('Absent'), 'danger'],
  unknown: [tr('Unknown [feminine]'), 'neutral'],
}

export function Reconciliation() {
  const [reports, set] = useState([]),
    [busy, loading] = useState(true),
    [error, fail] = useState(''),
    [editing, edit] = useState(null)
  const [plan, preview] = useState(null),
    [notice, inform] = useState('')
  const [batch, setBatch] = useState(null)
  const [excluded, setExcluded] = useState<string[]>([])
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
  const changes = applicableChanges(visible, false)
  async function prepareAll(everyProvider = false) {
    loading(true)
    fail('')
    inform('')
    setExcluded([])
    try {
      let selected = changes
      const skipped: string[] = []
      if (everyProvider) {
        const checks = await Promise.allSettled(reports.map((p) => syncProvider(p.kind)))
        const failed = new Set(reports.filter((_, i) => checks[i].status === 'rejected').map((p) => p.kind))
        const fresh = await comparison()
        set(fresh)
        const available = fresh.filter((p) => p.ready && !failed.has(p.kind))
        selected = applicableChanges(available, true)
        const eligible = new Set(selected.map(({ row }) => row))
        for (const p of fresh) {
          if (!available.includes(p)) {
            skipped.push(providers[p.kind] + ' · ' + tr('Inventory not available.'))
            continue
          }
          for (const row of p.items) {
            if (row.status === 'aligned' || eligible.has(row)) continue
            const reason = row.status !== 'changed'
              ? comparisonStates[row.status][0]
              : row.service_id && !p.service_writable
                ? tr('Read-only') + ' · PILOT_PROVIDER_WRITES=1' + (p.kind === 'npm' ? ' + HTTPS' : '')
                : tr('Read-only')
            skipped.push(providers[p.kind] + ' · ' + resourceName(row.desired) + ' · ' + reason)
          }
        }
      }
      const plans = []
      for (const { row, revision, provider } of selected) {
        try {
          const p = await planProvider(row.kind, row.desired.key, revision, row.service_id)
          if (p.writes === 1) {
            if (p.provider !== provider || p.comparison.service_id !== row.service_id)
              throw Error(tr('The differences have changed. Prepare a new preview.'))
            plans.push(p)
          }
        } catch (e) {
          if (!everyProvider) throw e
          skipped.push(providers[provider] + ' · ' + resourceName(row.desired) + ' · ' + e.message)
        }
      }
      setExcluded(skipped)
      if (plans.length) setBatch(plans)
      else if (!skipped.length) inform(tr('Resource already aligned. No writing.'))
    } catch (e) {
      fail(e.message)
    } finally {
      loading(false)
    }
  }
  async function applyAll() {
    let count = 0
    try {
      await applyBatch(batch, comparison, planProvider, confirmProvider, () => count++, {
        expired: tr('Expired preview.'),
        unavailable: tr('Inventory not available.'),
        changed: tr('The differences have changed. Prepare a new preview.'),
      })
      await refresh()
      inform(count + (' ' + tr('Verified changes.')))
    } catch (e) {
      await refresh()
      fail(
        tr('Interrupted after') +
          ' ' +
          count +
          (' ' + tr('Verified changes on') + ' ') +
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
        inform(tr('Resource already aligned. No writing.'))
      } else preview(data)
    } catch (e) {
      fail(e.message)
    } finally {
      loading(false)
    }
  }
  async function refresh(sync = false) {
    if (sync) setExcluded([])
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
  const exclusions = excluded.length > 0 && (
    <Alert tone="warning">
      <strong>{tr('Excluded from reconciliation')} ({excluded.length})</strong>
      {excluded.map((message, i) => <div key={i}>{message}</div>)}
    </Alert>
  )
  return (
    <main className="wrap">
      <div className="heading">
        <div>
          <h1>{tr('Reconciliation')}</h1>
          <p>
            {tr('Compare inventory with static rules and services.')}{' '}
            {reports.some((p) => p.writable)
              ? tr('Each writing on the provider requires confirmation.')
              : tr('The changes remain in Pilot.')}
          </p>
        </div>
        <div className="actions">
          <Button disabled={busy || !reports.length} onClick={() => prepareAll(true)}>
            <Wrench /> {tr('Apply desired state to all providers')}
          </Button>
          {changes.length > 1 && (
            <Button variant="secondary" disabled={busy} onClick={() => prepareAll()}>
              {tr('Group Preview (')}
              {changes.length})
            </Button>
          )}
          <a className="host-link" href="#/settings">
            {tr('Manage providers')}
          </a>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => refresh(true)}
          >
            <RefreshCw className={busy ? 'spin' : ''} />
            {tr('Verification of inventories')}
          </Button>
        </div>
      </div>
      <div className="catalog-stack catalog">
        {error && <Alert tone="danger">{error}</Alert>}
        {notice && <Alert tone="success">{notice}</Alert>}
        {!batch && exclusions}
        {!busy && !error && !reports.length && (
          <section className="panel plan">
            <a className="host-link" href="#/settings">
              {tr('Connect a provider to start')}
            </a>
          </section>
        )}
        {!!reports.length && (
          <div className="plan-row">
            <Input
              aria-label={tr('Search in comparison')}
              placeholder={tr('Search domain, service or value')}
              value={query}
              onValueChange={search}
            />
            <Picker
              aria-label={tr('Comparison status')}
              value={status}
              onValueChange={filter}
              options={['', ...Object.keys(comparisonStates)].map((k) => [
                k,
                (k ? comparisonStates[k][0] : tr('All states')) +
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
                {tr('Reset filters')}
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
                {tr(
                  'Inventory not available or expired. Check the provider before comparing the resources.',
                )}
              </Alert>
            )}
            {!!p.total && !p.items.length && (
              <p>{tr('No resource matches the filters.')}</p>
            )}
            {!p.total && (
              <p>
                {tr(
                  'Here are the resources created manually in Pilot and those managed by the services.',
                )}
              </p>
            )}
            <div className="actions">
              {Object.keys(titles)
                .filter((k) => k === 'records' ? p.kind !== 'npm' : p.kind === 'npm')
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
                        {row.service || tr('Static')} ·{' '}
                        {item.upstream ||
                          item.value ||
                          tr('Associated certificate')}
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
                            {tr('Preview')}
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
                          {tr('Edit')}
                        </Button>
                      )}
                    </div>
                  </div>
                  {row.reason && <Alert tone="warning">{row.reason}</Alert>}
                  {!!row.changes.length && (
                    <div className="comparison-fields">
                      <strong>{tr('Field')}</strong>
                      <strong>{tr('Observed')}</strong>
                      <strong>{tr('Expected')}</strong>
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
          title={tr('Group Reconciliation')}
          description={tr(
            'The changes are applied in order. If a control fails, the changes already verified remain active.',
          )}
          submitLabel={
            tr('Confirm') + ' ' + batch.length + (' ' + tr('changes'))
          }
          close={() => setBatch(null)}
          save={applyAll}
        >
          {exclusions}
          {batch.map(({ id, provider, comparison: r }) => (
            <section key={id}>
              <strong>
                {providers[provider]} · {r.service || tr('Static')} · {titles[r.kind]} · {resourceName(r.desired)}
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
          title={tr('Confirm change on provider')}
          submitLabel={tr('Confirm and apply')}
          description={
            providers[plan.provider] +
            ' · ' +
            (plan.comparison.desired.domain || plan.comparison.desired.name) +
            (' ' + tr('· 1 write'))
          }
          close={() => preview(null)}
          save={async () => {
            try {
              await confirmProvider(plan.id)
              await refresh()
              inform(tr('Applied and verified modification.'))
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
              {tr('No publication on the host. Administrative SSH unchanged.')}
            </p>
          )}
          {plan.comparison.changes.map((c) => (
            <p className="catalog-url" key={c.field}>
              <strong>{c.field}</strong> · {c.actual} → {c.expected}
            </p>
          ))}
          {!!plan.certificate && (
            <p>
              {tr('NPM certificate #')}
              {plan.certificate}
            </p>
          )}
          <p>
            {tr('Expiry of the plan ·')} {date(plan.expires_at)}
          </p>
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
      submitLabel={tr('Save configuration')}
      title={tr('Change static configuration')}
      description={
        tr('Save the expected value for') +
        ' ' +
        (editing.desired.domain || editing.desired.name) +
        (editing.desired.path || '') +
        tr(
          '. Open Reconciliation to review and apply the changes to the provider.',
        )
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
            ? tr('Destination (host:port)')
            : editing.kind !== 'records'
              ? tr('HTTP or HTTPS destination')
              : tr('Value') + ' ' + editing.desired.record_type
        }
      >
        <Input
          name="value"
          required
          defaultValue={editing.desired.upstream || editing.desired.value}
        />
      </FormField>
      {editing.kind === 'streams' && (
        <FormField label={tr('Internal listening NPM (IP:port)')}>
          <Input required name="listen" defaultValue={editing.desired.listen} />
        </FormField>
      )}
      {editing.kind === 'locations' && (
        <p>{tr('The other custom rules and directives remain unchanged.')}</p>
      )}
      {editing.kind === 'redirects' && (
        <>
          <FormField label={tr('HTTP code')}>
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
            {tr('Keep path and queries')}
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
          {tr('TLS with verified certificate')}
        </label>
      )}
    </Editor>
  )
}

function ServiceAlignment({ kind, row, service, close, refresh }) {
  const [plan, setPlan] = useState(null)
  return (
    <Editor
      title={tr('Align with service')}
      description={
        plan?.writes === 0
          ? tr('The resource is already aligned.')
          : tr('Pilot only applies the values defined by the service.')
      }
      close={close}
      submitLabel={
        plan
          ? plan.writes
            ? tr('Confirm on provider')
            : tr('Close')
          : tr('Prepare plan')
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
