import { tr, locale } from './i18n.ts'
import React from 'react'
import { Button, FormField, Input } from '@avel/ui'
import {
  Activity,
  SlidersHorizontal,
  Globe,
  Network,
  ShieldCheck,
  ShieldAlert,
  Cable,
  Route,
  Boxes,
  Server,
  Container,
} from 'lucide-react'
import { Status } from './Overview'
import { serviceState } from './operations'

const defaults = {
  path: '/',
  codes: '200-399',
  interval: 15,
  public_interval: 30,
  timeout: 3,
  failures: 3,
}
const times = [
  ['interval', tr('Application (s)'), 5, 300],
  ['public_interval', tr('Domain (s)'), 5, 300],
  ['timeout', 'Timeout (s)', 1, 10],
  ['failures', tr('Consecutive errors'), 1, 10],
] as const
const layers = [
  ['public', tr('Domain'), Globe],
  ['dns', 'DNS', Network],
  ['tls', tr('TLS certificate'), ShieldCheck],
  ['proxy', tr('Proxy port'), Cable],
  ['route', tr('Configuration NPM'), Route],
  ['origin', tr('Application'), Boxes],
  ['host', 'Host', Server],
  ['container', 'Container', Container],
] as const

export function healthValues(form) {
  const config = Object.fromEntries(
    Object.keys(defaults).map((key) => {
      const value = form.get('health_' + key)
      return [
        key,
        typeof defaults[key] === 'number' ? Number(value) : value.trim(),
      ]
    }),
  )
  if (form.has('health_skip_origin_tls_verify'))
    config.skip_origin_tls_verify = true
  return config
}
export function HealthFields({
  config = defaults,
  upstream,
}: {
  config?: typeof defaults & { skip_origin_tls_verify?: boolean }
  upstream: string
}) {
  return (
    <div className="health-fields">
      <FormField label={tr('Verification path')}>
        <Input
          name="health_path"
          required
          maxLength={256}
          defaultValue={config.path}
        />
      </FormField>
      <FormField label={tr('Accepted HTTP Codes')}>
        <Input
          name="health_codes"
          required
          maxLength={100}
          defaultValue={config.codes}
        />
      </FormField>
      <small>
        {tr(
          'Use a read-only path like /health. You can indicate multiple comma-separated codes or ranges, for example 200-299,301,302.',
        )}
      </small>
      {times.map(([key, label, min, max]) => (
        <FormField key={key} label={label}>
          <Input
            type="number"
            name={'health_' + key}
            min={min}
            step={min === 5 ? 5 : 1}
            max={max}
            required
            defaultValue={config[key]}
          />
        </FormField>
      ))}
      <small>
        {tr(
          'The ranges are multiples of 5 seconds. At the indicated Pilot threshold confirms the error or offline status.',
        )}
      </small>
      {/^https:\/\//i.test(upstream) && (
        <label className="health-tls-option" key={upstream}>
          <ShieldAlert aria-hidden="true" size={18} />
          <span>
            <strong>{tr('Ignore the TLS certificate of origin')}</strong>
            <small>
              {tr(
                'The connection remains encrypted, but Pilot does not verify the identity of the origin. The public domain remains verified.',
              )}
            </small>
          </span>
          <input
            type="checkbox"
            role="switch"
            name="health_skip_origin_tls_verify"
            defaultChecked={config.skip_origin_tls_verify === true}
          />
        </label>
      )}
    </div>
  )
}

export function ServiceHealth({ service, configure }) {
  const { status, health_config: config } = service
  if (!config) return null
  const checks = status?.checks ?? {}
  return (
    <section className="panel health-panel">
      <div className="health-row">
        <h2 className="service-card-title">
          <Activity aria-hidden="true" />
          {tr('Availability')}
        </h2>
        <Button variant="secondary" size="sm" onClick={configure}>
          <SlidersHorizontal />
          {tr('Configure checks')}
        </Button>
      </div>
      <p>
        {service.maintenance
          ? tr('Controls suspended during maintenance.')
          : status?.message ||
            (!checks.public
              ? service.managed_resources?.includes('routes')
                ? tr('Waiting for domain verification.')
                : tr(
                    'Domain verification available with a proxy managed by Pilot.',
                  )
              : tr('Controls performed by the Pilot server network.'))}
      </p>
      {config.skip_origin_tls_verify &&
        /^https:\/\//i.test(service.upstream) && (
          <div className="health-tls-notice">
            <ShieldAlert aria-hidden="true" size={16} />
            {tr('TLS certificate verification of deactivated origin')}
          </div>
        )}
      {!service.maintenance && (
        <>
          <div className="health-grid">
            {layers.map(([key, label, Icon]) => {
              const c = checks[key]
              if (!c) return null
              return (
                <div className="health-check" key={key}>
                  <div className="health-row">
                    <strong className="service-card-title">
                      <Icon aria-hidden="true" />
                      {label}
                    </strong>
                    <Status value={serviceState({ status: c })} />
                  </div>
                  <div>{c.detail}</div>
                  <small>
                    {c.ms != null && c.ms + ' ms · '}
                    {Date.parse(c.at) > 0
                      ? new Date(c.at).toLocaleTimeString(locale)
                      : tr('Pending')}
                  </small>
                </div>
              )
            })}
          </div>
          <small>
            GET {config.path} {tr('· Domain every')} {config.public_interval}{' '}
            {tr('s · Application each')} {config.interval} s · Timeout{' '}
            {config.timeout} {tr('s · Threshold')} {config.failures}
          </small>
        </>
      )}
    </section>
  )
}
