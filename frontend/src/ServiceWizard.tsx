import { resourceProvider } from './providers.ts'
import { tr } from './i18n.ts'
import React, { useRef, useState } from 'react'
import {
  Alert,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  FormField,
  Input,
} from '@avel/ui'
import {
  Check,
  Plus,
  Trash2,
  Globe,
  Route,
  ArrowRightLeft,
  Cable,
} from 'lucide-react'
import { changeResource, providerList } from './api'
import { HealthFields, healthValues } from './ServiceHealth'
import './service-wizard.css'

const steps = [tr('Essential'), tr('Monitoring'), tr('Advanced')]
const groups = [
  ['paths', tr('Paths'), tr('Add path'), Route],
  ['routes', tr('Additional names'), tr('Add Name'), Globe],
  ['redirects', 'Redirect', tr('Add redirect'), ArrowRightLeft],
  ['streams', 'Stream TCP/UDP', tr('Add stream'), Cable],
] as const
function Rules({
  kind,
  title,
  add,
  icon: Icon,
  domain,
  tls = false,
}: {
  kind: string
  title: string
  add: string
  icon: import('lucide-react').LucideIcon
  domain?: string
  tls?: boolean
}) {
  const [rows, setRows] = useState([])
  const seq = useRef(0)
  return (
    <section className="wizard-group">
      <header>
        <Icon />
        <strong>{title}</strong>
        <Button
          type="button"
          variant="secondary"
          aria-label={add}
          onClick={() => setRows([...rows, seq.current++])}
        >
          <Plus /> {tr('Add')}
        </Button>
      </header>
      {rows.length > 0 && (
        <small>
          {
            {
              paths: tr(
                'The service proxy forwards each prefix to a different destination.',
              ),
              routes:
                tr(
                  'Proxy separated to the same initial destination, without paths.',
                ) +
                ' ' +
                (tls
                  ? tr('We need a certificate already available in NPM.')
                  : ''),
              redirects: tr(
                'The starting domain receives HTTP requests. HTTPS requires a certificate already available in NPM.',
              ),
              streams: tr(
                'Listening to 0.0.0.0. We need a licensed port in the NPM inventory.',
              ),
            }[kind]
          }
        </small>
      )}
      {rows.map((id, i) => {
        const name = (key) => kind + '_' + id + '_' + key
        return (
          <div key={id} className="wizard-row" data-rule={kind}>
            <input type="hidden" name={kind} value={id} />
            {kind === 'paths' ? (
              <FormField label={tr('Path')}>
                <Input
                  required
                  name={name('path')}
                  pattern="/[a-zA-Z0-9_\/\-]+"
                  placeholder="/api"
                />
              </FormField>
            ) : kind === 'streams' ? (
              <FormField label={tr('Listening port')}>
                <Input
                  required
                  name={name('port')}
                  type="number"
                  min={1}
                  max={65535}
                  placeholder="2222"
                />
              </FormField>
            ) : (
              <FormField
                label={
                  kind === 'routes'
                    ? tr('Additional Name')
                    : tr('Departure domain')
                }
              >
                <Input
                  required
                  name={name('domain')}
                  placeholder="www.example.com"
                />
              </FormField>
            )}
            {kind !== 'routes' && (
              <FormField label={tr('Destination')}>
                <Input
                  required
                  type={kind === 'streams' ? 'text' : 'url'}
                  name={name('upstream')}
                  placeholder={
                    kind === 'streams' ? 'host:22' : 'http://host:8080'
                  }
                  defaultValue={
                    kind === 'redirects'
                      ? (tls ? 'https://' : 'http://') + domain
                      : undefined
                  }
                />
              </FormField>
            )}
            <Button
              type="button"
              variant="secondary"
              aria-label={tr('Remove ·') + ' ' + title + ' ' + (i + 1)}
              onClick={() => setRows(rows.filter((r) => r !== id))}
            >
              <Trash2 />
            </Button>
            {kind === 'streams' && (
              <select aria-label={tr('Protocol')} name={name('protocol')}>
                <option value="tcp">TCP</option>
                <option value="udp">UDP</option>
              </select>
            )}
            {kind === 'redirects' && (
              <div className="wizard-options">
                <select aria-label={tr('HTTP code')} name={name('code')}>
                  {[301, 302, 303, 307, 308].map((n) => (
                    <option key={n}>{n}</option>
                  ))}
                </select>
                <label>
                  <input
                    type="checkbox"
                    name={name('preserve')}
                    defaultChecked
                  />{' '}
                  {tr('Keep track')}
                </label>
                <label>
                  <input type="checkbox" name={name('tls')} /> TLS
                </label>
              </div>
            )}
          </div>
        )
      })}
    </section>
  )
}

function readRules(form) {
  const paths = [],
    jobs = []
  const primary = form.get('domain').trim().toLowerCase().replace(/\.$/, '')
  const names = new Set([primary])
  const ports = new Set()
  for (const [kind, title] of groups)
    for (const id of form.getAll(kind)) {
      const get = (k) => form.get(kind + '_' + id + '_' + k)?.trim()
      const upstream = get('upstream')
      if (kind === 'paths') {
        const path = get('path')
        if (
          paths.some((p) => p.path.startsWith(path) || path.startsWith(p.path))
        )
          throw Error(tr('Use routes that do not overlap.'))
        paths.push({ path, upstream })
      } else if (kind === 'streams') {
        const listen = '0.0.0.0:' + Number(get('port'))
        const protocol = get('protocol')
        if (ports.has(protocol + listen))
          throw Error(tr('Port already indicated for this protocol.'))
        ports.add(protocol + listen)
        jobs.push({
          kind,
          item: { listen, protocol, upstream },
          label: title + ' · ' + listen + ' → ' + upstream,
        })
      } else {
        const domain = get('domain').toLowerCase().replace(/\.$/, '')
        if (names.has(domain))
          throw Error(tr('Duplicate Domain ·') + ' ' + domain)
        names.add(domain)
        const item =
          kind === 'routes'
            ? {
                domain,
                upstream: form.get('upstream'),
                tls: form.has('tls'),
                websocket: form.has('websocket'),
              }
            : {
                domain,
                upstream,
                tls: !!get('tls'),
                preserve: !!get('preserve'),
                code: Number(get('code')),
              }
        jobs.push({
          kind,
          item,
          label: title + ' · ' + domain + ' → ' + item.upstream,
        })
        jobs.push({
          kind: 'records',
          item: {
            name: domain,
            record_type: 'CNAME',
            value: primary,
            ttl: 1,
            proxied: false,
          },
          label: 'DNS · ' + domain,
        })
      }
    }
  return { paths, jobs }
}

async function prepare(job, providers, checkOnly = false) {
  const provider = providers.find(
    (p) => p.kind === resourceProvider(job.kind, providers),
  )
  if (!provider?.writable)
    throw Error(tr('Check provider data'))
  const plan = await changeResource({
    check_only: checkOnly,
    revision: provider.revision,
    kind: job.kind,
    action: 'create',
    item: job.item,
  })
  if (!checkOnly && !plan.id) throw Error(tr('Plan not available.'))
  return plan.id
}

export function ServiceWizard({
  children,
  notice,
  disabled,
  close,
  save,
  complete,
}) {
  const ref = useRef(null)
  const [step, go] = useState(0)
  const [summary, setSummary] = useState<{
    domain?: string
    upstream?: string
    tls?: boolean
    health?: ReturnType<typeof healthValues>
  }>({})
  const [busy, setBusy] = useState(''),
    [error, fail] = useState('')
  function navigate(next) {
    const form = ref.current
    if (next > step) {
      for (const el of form.querySelectorAll(
        'section[data-step]:not([hidden]) input',
      ))
        if (!el.reportValidity()) return
      if (disabled) return
    }
    const data = new FormData(form)
    if (next > step && step === 0) {
      const url = new URL(String(data.get('upstream')))
      if (
        !String(data.get('name')).trim() ||
        !/^[a-z0-9.-]+$/i.test(String(data.get('domain')).trim())
      )
        return fail(tr('Check the name and domain of the service.'))
      if (
        !['http:', 'https:'].includes(url.protocol) ||
        url.username ||
        url.password ||
        url.pathname !== '/' ||
        url.search ||
        url.hash
      )
        return fail(
          tr('Use an HTTP or HTTPS destination without path or credentials.'),
        )
    }
    if (next > step && step === 1) {
      const { path, codes } = healthValues(data)
      if (
        !/^\/[a-zA-Z0-9._~/-]*$/.test(path) ||
        path.includes('//') ||
        path.includes('..')
      )
        return fail(tr('Use a verification path like /health.'))
      if (
        codes.split(',').some((value) => {
          const [low, high] = value.trim().split('-')
          return (
            !/^[2-5]\d{2}(-[2-5]\d{2})?$/.test(value.trim()) ||
            (high && low > high)
          )
        })
      )
        return fail(tr('Check HTTP codes and ranges.'))
    }
    setSummary({
      domain: String(data.get('domain')).trim(),
      upstream: String(data.get('upstream')),
      tls: data.has('tls'),
      health: healthValues(data),
    })
    fail('')

    go(next)
    form.closest('.avel-dialog')?.scrollTo(0, 0)
  }
  async function submit(e) {
    e.preventDefault()
    if (busy || disabled) return
    if (step < 2) return navigate(step + 1)
    if (!ref.current.reportValidity()) return
    const form = new FormData(ref.current)
    fail('')
    try {
      const { paths, jobs } = readRules(form)
      // Check permissions and conflicts before creating the service. Publication
      // changes both inventories, so plans must be refreshed before each write.
      if (jobs.length) {
        setBusy(tr('Verify resources…'))
        const providers = await providerList()
        for (const job of jobs) {
          try {
            await prepare(job, providers, true)
          } catch (err) {
            throw Error(job.label + ' · ' + err.message)
          }
        }
      }
      setBusy(tr('Publication in progress…'))
      const result = await save(form, {
        health_config: healthValues(form),
        ...(paths.length ? { paths } : {}),
      })
      const resources = []
      for (const job of jobs) {
        if (!result.published || resources.some((r) => r.error)) {
          resources.push({ ...job, error: tr('Not performed [feminine]') })
          continue
        }
        setBusy(
          tr('Resource') +
            ' ' +
            (resources.length + 1) +
            (' ' + tr('of') + ' ') +
            jobs.length +
            '…',
        )
        try {
          const id = await prepare(job, await providerList())
          await changeResource({ id })
          resources.push(job)
        } catch (err) {
          resources.push({ ...job, error: err.message })
        }
      }
      complete({ ...result, resources })
    } catch (err) {
      fail(err.message)
      setBusy('')
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) close()
      }}
    >
      <DialogContent className="service-wizard">
        <DialogTitle>{tr('New service')}</DialogTitle>
        <DialogDescription>{notice}</DialogDescription>
        <form noValidate ref={ref} onSubmit={submit}>
          <nav aria-label={tr('Service creation')}>
            {steps.map((label, i) => (
              <button
                key={i}
                type="button"
                aria-current={step === i ? 'step' : undefined}
                disabled={!!busy || i > step}
                onClick={() => navigate(i)}
              >
                <span>{step > i ? <Check /> : i + 1}</span>
                {label}
              </button>
            ))}
          </nav>
          <fieldset disabled={!!busy}>
            <section data-step hidden={step !== 0} className="wizard-main">
              {children}
            </section>
            <section data-step hidden={step !== 1}>
              <strong>{tr('Checks for availability')}</strong>
              <small>
                {tr(
                  'You can keep the proposed values and change them after publication.',
                )}
              </small>
              <HealthFields upstream={summary.upstream} />
            </section>
            <section data-step hidden={step !== 2}>
              <div className="wizard-summary">
                <strong>{summary.domain}</strong> → {summary.upstream}
                <small>
                  {summary.tls ? 'HTTPS' : 'HTTP'} {tr('· Verification')}{' '}
                  {summary.health?.path} {tr('every')}{' '}
                  {summary.health?.interval} s
                  {summary.health?.skip_origin_tls_verify &&
                    ' ' + tr('· TLS certificate of origin ignored')}
                </small>
              </div>
              <small>
                {tr(
                  'Optional options. Additional names and redirects also create a CNAME towards the main domain. These resources and streams are managed in «Resources» and are not deleted with the service.',
                )}
              </small>
              {groups.map(([kind, title, add, icon]) => (
                <Rules key={kind} {...{ kind, title, add, icon, ...summary }} />
              ))}
            </section>
          </fieldset>
          {error && <Alert tone="danger">{error}</Alert>}
          <footer>
            <Button
              type="button"
              variant="secondary"
              disabled={!!busy}
              onClick={close}
            >
              {tr('Cancel')}
            </Button>
            {step > 0 && (
              <Button
                type="button"
                variant="secondary"
                disabled={!!busy}
                onClick={() => navigate(step - 1)}
              >
                {tr('Back')}
              </Button>
            )}
            <Button type="submit" disabled={!!busy || disabled}>
              {busy || (step === 2 ? tr('Create and publish') : tr('Next'))}
            </Button>
          </footer>
        </form>
      </DialogContent>
    </Dialog>
  )
}
