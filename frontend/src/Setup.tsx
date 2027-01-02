import { tr, language, languages, changeLanguage } from './i18n.ts'
import { routerChoices, routerName } from './router'
import { PVEFields, usePVE } from './PVE'
import { RouterForm, RouterIcon } from './RouterForm'
import React, { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, FormField, OtpField } from '@avel/ui'
import {
  Check,
  Copy,
  ChevronRight,
  Clock,
  ShieldCheck,
  Cloud,
  Waypoints,
  GitBranch,
  Save,
  Server,
} from 'lucide-react'
import {
  readSetup,
  savePVE,
  writeSetup,
  providerList,
  syncProvider,
  configureProvider,
  monitorSnapshot,
  chatPermissionsKey,
} from './api'
import { Picker } from './Picker'
import { Confirm } from './Overview'
import { ServiceEditor } from './Catalog'
import { AgentPanel, HostList } from './AgentPanel'
import { Backup } from './Backup'
import type { Credentials } from './pilotOld'
import { LegacyFile, LegacyServices } from './LegacyImport'
import { copyCommand } from './copyCommand'
import './setup.css'

const steps = [
  tr('Administrator'),
  tr('Provider'),
  tr('Agent'),
  tr('Monitoring'),
  tr('Assistant'),
  tr('Summary'),
]
const providers = {
  cloudflare: 'Cloudflare',
  technitium: 'Technitium DNS Server',
  npm: 'Nginx Proxy Manager',
  gitea: 'Gitea / GitLab',
  router: 'Router',
  pve: 'Proxmox VE',
}
const gitName = (config) =>
  config.PILOT_GIT_PROVIDER === 'gitlab' ? 'GitLab' : 'Gitea'
const gitURL = (config) =>
  config.PILOT_GIT_PROVIDER === 'gitlab'
    ? config.PILOT_GITLAB_URL
    : config.PILOT_GITEA_URL
const channels = {
  Telegram: 'PILOT_TELEGRAM_CHAT_ID',
  Gotify: 'PILOT_GOTIFY_URL',
  Webhook: 'PILOT_WEBHOOK_URL',
}
const values = (e) => Object.fromEntries(new FormData(e.currentTarget))
function Field({ label, name, ...props }) {
  return (
    <FormField label={label} id={'setup-' + name}>
      <Input id={'setup-' + name} name={name} required {...props} />
    </FormField>
  )
}
function Choice({ label, choices, value, select }) {
  return (
    <FormField label={label}>
      <Picker
        aria-label={label}
        options={Object.entries(choices)}
        value={value}
        onValueChange={select}
      />
    </FormField>
  )
}
function SetupCommand() {
  const command = 'docker exec pilot /pilot-server setup-code'
  const ref = useRef<HTMLElement>(null)
  const [copied, setCopied] = useState<boolean | null>(null)
  useEffect(() => {
    if (!copied) return
    const timer = setTimeout(() => setCopied(null), 2500)
    return () => clearTimeout(timer)
  }, [copied])
  return (
    <>
      <div className="setup-actions setup-command">
        <code ref={ref}>{command}</code>
        <Button
          type="button"
          variant="secondary"
          onClick={async () =>
            setCopied(await copyCommand(command, ref.current))
          }
        >
          {copied ? <Check /> : <Copy />}
          <span aria-live="polite">
            {copied ? tr('Copied') : tr('Copy command')}
          </span>
        </Button>
      </div>
      {copied === false && (
        <Alert tone="warning">
          {tr('Select and copy the command manually.')}
        </Alert>
      )}
    </>
  )
}

function FactorEnrollment({ data: key }) {
  return (
    <>
      <p>
        {tr(
          'Scan the QR with the authentication app or enter the manual key (TOTP, 30 seconds).',
        )}
      </p>
      <img
        width="200"
        height="200"
        style={{ alignSelf: 'center' }}
        alt={tr('QR code for the authentication app')}
        src={'data:image/png;base64,' + key.qr}
      />
      <code data-seed>{key.seed}</code>
      <OtpField label={tr('6-digit code')} />
      <h2>{tr('Recovery codes')}</h2>
      <p>
        {tr(
          'Store them in a safe place. Each replaces the app code for only one access.',
        )}
      </p>
      <div className="setup-pair">
        {key.recovery.map((c) => (
          <code key={c}>{c}</code>
        ))}
      </div>
      <label>
        <input required type="checkbox" />{' '}
        {tr('I have saved my recovery codes')}
      </label>
    </>
  )
}

function Security({ state, update, run }) {
  const [key, setKey] = useState(null)
  const [changing, setChanging] = useState(false)
  const enabled = state.mfa
  const label = enabled ? tr('Disable OTP') : tr('Enable OTP')
  function start() {
    run(async () => {
      if (!enabled) setKey(await writeSetup('mfa', { action: 'prepare' }))
      setChanging(true)
    })
  }
  function cancel() {
    setKey(null)
    setChanging(false)
  }
  function submit(e) {
    e.preventDefault()
    const data = values(e)
    run(
      async () => {
        const result = await writeSetup('mfa', {
          action: enabled ? 'disable' : 'enable',
          password: data.password,
          otp: data.otp,
        })
        cancel()
        update(result)
      },
      enabled ? tr('OTP deactivated.') : tr('OTP activated.'),
    )
  }
  return (
    <>
      <h2>{tr('Two-factor authentication')}</h2>
      <p>
        {enabled
          ? tr(
              'After you enter your password, Pilot asks for a code from your authenticator app or a recovery code.',
            )
          : tr(
              'OTP deactivated. Username and password are sufficient to access.',
            )}
      </p>
      {!changing ? (
        <div className="setup-actions">
          <Button type="button" onClick={start}>
            {label}
          </Button>
        </div>
      ) : (
        <form onSubmit={submit}>
          {enabled ? (
            <OtpField label={tr('6-digit code')} allowRecovery />
          ) : (
            <FactorEnrollment data={key} />
          )}
          <Field
            label={tr('Current password')}
            name="password"
            type="password"
            autoComplete="current-password"
          />
          <p>
            {tr('This change will sign you out of all other sessions.')}
            {enabled && ' ' + tr('The recovery codes will stop working.')}
          </p>
          <div className="setup-actions">
            <Button
              type="button"
              variant="secondary"
              onClick={() => run(cancel)}
            >
              {tr('Cancel')}
            </Button>
            <Button type="submit">{label}</Button>
          </div>
        </form>
      )}
    </>
  )
}

function Admin({ run, onLogin }) {
  const [enabled, setEnabled] = useState(true)
  const [key, setKey] = useState(null)
  const [code, setCode] = useState('')
  function submit(e) {
    e.preventDefault()
    const data = values(e)
    run(async () => {
      if (!key) {
        setKey(await writeSetup('prepare', { code: code.trim() }))
        return
      }
      if (data.password !== data.repeat)
        throw Error(tr("Passwords don't match."))
      const { token } = await writeSetup('admin', {
        code: code.trim(),
        password: data.password,
        otp: data.otp,
        skipOTP: !enabled,
      })
      sessionStorage.removeItem(chatPermissionsKey)
      sessionStorage.setItem('pilot.session', token)
      onLogin()
    })
  }
  return (
    <form onSubmit={submit}>
      {!key ? (
        <>
          <p>
            {tr(
              'Run this command on the Docker host running Pilot. The code is valid for 10 minutes and can be used once.',
            )}
          </p>
          <SetupCommand />
          <Field
            label={tr('Installation code')}
            name="code"
            type="password"
            autoComplete="off"
            value={code}
            onValueChange={setCode}
          />
          <Button type="submit">{tr('Check code')}</Button>
        </>
      ) : (
        <>
          <p>
            {tr('Create a password for')} <strong>admin</strong>
            {tr('. Use 12 to 72 bytes.')}
          </p>
          <div className="setup-pair">
            <Field
              label={tr('Password')}
              name="password"
              type="password"
              minLength={12}
              autoComplete="new-password"
            />
            <Field
              label={tr('Repeat password')}
              name="repeat"
              type="password"
              autoComplete="new-password"
            />
          </div>
          <h2>{tr('Two-factor authentication')}</h2>
          <label>
            <input
              type="checkbox"
              checked={enabled}
              onChange={(e) => setEnabled(e.target.checked)}
            />{' '}
            {tr('Require a one-time code at sign-in (recommended)')}
          </label>
          {enabled ? (
            <FactorEnrollment data={key} />
          ) : (
            <p>
              {tr('You can enable it later under Settings → Administrator.')}
            </p>
          )}
          <div className="setup-actions">
            <Button
              variant="secondary"
              type="button"
              onClick={() => setKey(null)}
            >
              {tr('Back')}
            </Button>
            <Button type="submit">{tr('Create administrator')}</Button>
          </div>
        </>
      )}
    </form>
  )
}

const descriptions = {
  cloudflare: tr('DNS records'),
  technitium: tr('DNS records'),
  npm: tr('Proxy, certificates and redirects'),
  gitea: 'Repository Git',
  router: routerChoices,
  pve: tr('Nodes, VMs, LXC containers and storage'),
}
function PVEForm({ connection, run, editing }) {
  const { sources, error, refresh } = connection
  const [selected, select] = useState(null)
  if (error)
    return (
      <Alert tone="warning">
        {error}{' '}
        <button type="button" className="host-link" onClick={refresh}>
          {tr('Retry')}
        </button>
      </Alert>
    )
  if (!sources) return <p>{tr('Loading sources…')}</p>
  const source = selected || {}
  function submit(e) {
    e.preventDefault()
    const config = values(e)
    run(
      async () => {
        await savePVE(source, config)
        select(null)
        await refresh()
      },
      source.id
        ? tr('Proxmox VE access updated.')
        : tr('Proxmox VE source connected.'),
    )
  }
  return (
    <div className="setup-pve">
      {sources.map((item) => (
        <div className="setup-row" key={item.id}>
          <div>
            <strong>{item.name}</strong>
            <small>
              {item.endpoint} · {item.stale ? tr('Stale data') : tr('Linked')}
            </small>
          </div>
          <Button
            type="button"
            variant="secondary"
            onClick={() => select(item)}
          >
            {tr('Update access')}
          </Button>
        </div>
      ))}
      {sources.length > 0 && !selected ? (
        <div className="setup-actions">
          <Button type="button" onClick={() => select({})}>
            {tr('Add source')}
          </Button>
          {editing && (
            <a className="host-link" href="#/pve">
              {tr('Open inventory')}
            </a>
          )}
        </div>
      ) : (
        <form key={source.id || 'new'} onSubmit={submit}>
          <p>
            {tr(
              'Pilot checks the inventory and saves the token in Secret. You can use the same token to enable VM management in Proxmox VE.',
            )}
          </p>
          <PVEFields source={source} />
          <div className="setup-actions">
            <Button type="submit">{tr('Verify and save')}</Button>
            {sources.length > 0 && (
              <Button
                type="button"
                variant="secondary"
                onClick={() => select(null)}
              >
                {tr('Cancel')}
              </Button>
            )}
          </div>
        </form>
      )}
    </div>
  )
}

function Providers(props) {
  const [draft, setDraft] = useState<Credentials>({})
  const [importId, setImportId] = useState(0)
  const pve = usePVE()
  const stale = pve.error || pve.sources?.some((source) => source.stale)
  const [active, pick] = useState(() => {
    const target = location.hash.split('/')[2]
    if (props.editing && target === 'gitlab') return 'gitea'
    return props.editing && Object.hasOwn(providers, target) ? target : null
  })
  return (
    <>
      <p>
        {tr(
          'Open only the providers you want to connect. You can add the others later by Settings.',
        )}
      </p>
      {__PILOT_OLD_IMPORT__ && !props.editing && (
        <LegacyFile
          name="config.yml"
          reset={() => {
            setDraft({})
            pick(null)
          }}
          run={props.run}
          load={async (text) => {
            const { readProviders } = await import('./pilotOld')
            const data = readProviders(text)
            for (const item of props.items) {
              if (item.secret_id) delete data[item.kind]
            }
            setDraft(data)
            setImportId((id) => id + 1)
            pick(Object.keys(data)[0] || null)
          }}
        >
          <small>
            {tr(
              'Review each imported provider and connect it to save its credentials. Linked providers are skipped.',
            )}
          </small>
          {Object.keys(draft).map((kind) => (
            <strong key={kind}>{providers[kind]}</strong>
          ))}
        </LegacyFile>
      )}
      {Object.entries(providers).map(([kind, title]) => {
        const item = props.items.find((p) => p.kind === kind)
        const connected =
          kind === 'pve'
            ? pve.sources?.length && !stale
            : kind === 'router'
              ? props.state.router
              : kind === 'gitea'
                ? gitURL(props.config)
                : item?.status === 'ready'
        const expanded = active === kind
        const Icon = {
          cloudflare: Cloud,
          technitium: Cloud,
          npm: Waypoints,
          gitea: GitBranch,
          router: RouterIcon,
          pve: Server,
        }[kind]
        return (
          <section className="setup-provider" key={kind}>
            <button
              className="setup-provider-head"
              aria-expanded={expanded}
              type="button"
              onClick={() => pick(expanded ? null : kind)}
            >
              {kind === 'router' ? <RouterIcon router={connected} /> : <Icon />}
              <span>
                <strong>
                  {kind === 'gitea' && connected
                    ? gitName(props.config)
                    : title}
                </strong>
                <small>
                  {kind === 'npm' && item?.secret_id
                    ? tr('Proxy IP ·') +
                      ' ' +
                      (props.config.PILOT_PROXY_IP || tr('Setup required'))
                    : kind === 'router' && connected
                      ? routerName(connected)
                      : item?.secret_id && ['cloudflare', 'technitium'].includes(kind)
                        ? [item.zone, item.domain_scope && 'Domain', item.acme_scope && 'ACME'].filter(Boolean).join(' · ')
                        : descriptions[kind]}
                </small>
              </span>
              <span className={connected ? 'setup-ok' : ''}>
                {connected
                  ? tr('Linked')
                  : item?.secret_id || (kind === 'pve' && stale)
                    ? tr('Needs review')
                    : tr('Connect')}
              </span>
              <ChevronRight />
            </button>
            {expanded && kind === 'router' && (
              <RouterForm {...props} close={() => pick(null)} />
            )}
            {expanded && kind === 'pve' && (
              <PVEForm
                connection={pve}
                run={props.run}
                editing={props.editing}
              />
            )}
            {expanded && kind !== 'router' && kind !== 'pve' && (
              <ProviderForm
                {...props}
                key={draft[kind] ? importId : 'manual'}
                draft={item?.secret_id ? undefined : draft[kind]}
                kind={kind}
                item={item}
                close={() => {
                  setDraft((old) => {
                    const next = { ...old }
                    delete next[kind]
                    return next
                  })
                  pick(null)
                }}
              />
            )}
          </section>
        )
      })}
    </>
  )
}
function ProxyIP({ value }) {
  return (
    <>
      <Field
        name="proxyIP"
        label={tr('Proxy IP')}
        defaultValue={value || ''}
        placeholder="192.168.1.10"
        autoComplete="off"
        spellCheck={false}
      />
      <small>
        {tr(
          'Enter the IPv4 or IPv6 on which the proxy receives web traffic. Pilot will use this address for the DNS records of new services.',
        )}
      </small>
    </>
  )
}
function ProviderForm({
  draft,
  kind,
  item,
  run,
  save,
  state,
  update,
  config,
  reload,
  close,
}) {
  const [git, setGit] = useState(() => {
    const target = location.hash.split('/')[2]
    return target === 'gitlab' || target === 'gitea'
      ? target
      : config.PILOT_GIT_PROVIDER || 'gitea'
  })
  const [disconnect, confirmDisconnect] = useState(false)
  const dns = kind === 'technitium' || kind === 'cloudflare'
  const [domain, setDomain] = useState(item?.domain_scope ?? true)
  const [acme, setAcme] = useState(item?.acme_scope ?? true)
  const scopes = dns ? { domain, acme } : undefined
  const [npmURL, setNpmURL] = useState(draft?.url || item?.endpoint || '')
  function submit(e) {
    e.preventDefault()
    const data = values(e)
    run(async () => {
      if (kind === 'gitea') await save({ section: git, ...data })
      else {
        const result = await writeSetup('provider-check', {
          kind,
          ...data,
          scopes,
          revision: state.revision,
          providerRevision: item?.revision || '',
        })
        update(result)
      }
      await reload()
      close()
    }, '')
  }
  const technitium = kind === 'technitium'
  const connectedNpm = kind === 'npm' && !!item?.secret_id
  return (
    <>
      {item?.secret_id &&
        ((state.step === 7 && kind === 'npm') || kind === 'cloudflare' || technitium) && (
          <>
            <div className="setup-actions">
              <Button
                type="button"
                variant="secondary"
                onClick={() =>
                  run(async () => {
                    await syncProvider(kind)
                    await reload()
                  }, tr('Inventory updated.'))
                }
              >
                {tr('Verify')}
              </Button>
              <Button
                type="button"
                variant="ghost"
                onClick={() => confirmDisconnect(true)}
              >
                {tr('Disconnect')}
              </Button>
            </div>
            {disconnect && (
              <Confirm
                title={
                  tr('Disconnect [question]') + ' ' + providers[kind] + '?'
                }
                description={tr(
                  'Pilot removes the inventory and local associations of the provider. Remote resources remain unchanged.',
                )}
                close={() => confirmDisconnect(false)}
                action={tr('Disconnect')}
                run={async () => {
                  await configureProvider(item, null)
                  await reload()
                  close()
                }}
              />
            )}
          </>
        )}
      {dns && (
        <div className="dns-scopes">
          <strong>{tr('DNS scopes')}</strong>
          <label>
            <input type="checkbox" checked={domain} onChange={(e) => setDomain(e.target.checked)} />
            Domain · {tr('DNS records')}
          </label>
          <label>
            <input type="checkbox" checked={acme} onChange={(e) => setAcme(e.target.checked)} />
            ACME · DNS-01
          </label>
          <small>{tr('Pilot writes to every provider with the selected scope. Leave both unchecked for read-only access.')}</small>
          {item?.secret_id && (
            <Button type="button" variant="secondary"
              disabled={domain === item.domain_scope && acme === item.acme_scope}
              onClick={() => run(async () => {
                update(await writeSetup('provider-check', {
                  kind, scopes, scopesOnly: true, revision: state.revision, providerRevision: item.revision,
                }))
                await reload()
                close()
              }, '')}>
              {tr('Save scopes')}
            </Button>
          )}
        </div>
      )}
      {connectedNpm && (
        <form
          onSubmit={(event) => {
            event.preventDefault()
            const { proxyIP } = values(event)
            run(
              () => save({ section: 'proxy', address: proxyIP }),
              tr('Proxy IP saved.'),
            )
          }}
        >
          <ProxyIP value={config.PILOT_PROXY_IP} />
          <Button type="submit">{tr('Save proxy IP')}</Button>
        </form>
      )}
      <form onSubmit={submit}>
        {kind === 'cloudflare' || technitium ? (
          <>
            {technitium && (
              <Field
                label={tr('Technitium panel URL')}
                name="url"
                type="url"
                defaultValue={item?.endpoint || ''}
                readOnly={!!item?.secret_id}
                placeholder="https://dns.example.com:53443"
              />
            )}
            <Field
              label={technitium ? tr('DNS zone') : tr('Cloudflare DNS zone')}
              name="zone"
              placeholder="example.com"
              defaultValue={item?.zone || draft?.zone || ''}
              readOnly={!!item?.zone}
              autoCapitalize="none"
              spellCheck={false}
            />
            <Field
              label={technitium ? tr('Technitium API token') : tr('Cloudflare API token')}
              name="token"
              defaultValue={draft?.token}
              type="password"
              autoComplete="off"
            />
            <small>
              {technitium
                ? tr('Use the panel URL without /api and a token with View, Modify and Delete permissions for the Primary or Forwarder zone.')
                : tr('Enter the zone name without https:// and an API token with Zone Read, DNS Read and DNS Edit permissions to publish services in this zone.')}
            </small>
          </>
        ) : kind === 'npm' ? (
          <>
            <Field
              name="url"
              type="url"
              label={tr('Nginx Proxy Manager panel URL')}
              placeholder="http://192.168.1.10:81"
              value={item?.secret_id ? item.endpoint : npmURL}
              readOnly={!!item?.secret_id}
              onValueChange={setNpmURL}
            />
            {!connectedNpm && (
              <ProxyIP value={draft?.proxyIP || config.PILOT_PROXY_IP} />
            )}
            <Field
              label={tr('Nginx Proxy Manager email')}
              defaultValue={draft?.email}
              name="email"
              type="email"
              autoComplete="username"
            />
            <Field
              label={tr('Nginx Proxy Manager password')}
              defaultValue={draft?.password}
              name="password"
              type="password"
              autoComplete="current-password"
            />
            <small>
              {tr(
                'Pilot stores encrypted emails and passwords to automatically reconnect to the NPM panel.',
              )}
            </small>
            {/^http:/i.test(item?.secret_id ? item.endpoint : npmURL) && (
              <Alert tone="warning">
                {tr(
                  'On HTTP emails and passwords travel clear. Use a trusted network.',
                )}
              </Alert>
            )}
          </>
        ) : (
          <>
            <Choice
              label={tr('Git provider')}
              choices={{ gitea: 'Gitea', gitlab: 'GitLab' }}
              value={git}
              select={setGit}
            />
            <React.Fragment key={git}>
              <Field
                label={git === 'gitlab' ? 'GitLab URL' : tr('Gitea URL')}
                name="url"
                type="url"
                defaultValue={
                  (git === 'gitlab'
                    ? config.PILOT_GITLAB_URL
                    : config.PILOT_GITEA_URL) || ''
                }
                placeholder={
                  git === 'gitlab'
                    ? 'https://gitlab.com'
                    : 'https://git.example.com'
                }
              />
              <Field
                label={
                  git === 'gitlab' ? 'GitLab token' : tr('Gitea provider token')
                }
                name="token"
                type="password"
                autoComplete="off"
              />
              <small>
                {git === 'gitlab'
                  ? tr(
                      'Use an API token with api scope and Maintainer access for webhooks. Add read_registry for private images.',
                    )
                  : tr(
                      'Pilot uses this token for repositories, Actions and webhooks. To record webhooks, write:repository and repository management permissions are required. For private images on Gitea, read:user and read:package are also available.',
                    )}
              </small>
            </React.Fragment>
            {gitURL(config) &&
              git !== (config.PILOT_GIT_PROVIDER || 'gitea') && (
                <Alert tone="warning">
                  {tr(
                    'Switching pauses Git synchronization for projects from the previous provider. Their settings and history are kept.',
                  )}
                </Alert>
              )}
          </>
        )}
        <Button type="submit">
          {connectedNpm ? tr('Update Credentials') : tr('Verify and connect')}
        </Button>
      </form>
    </>
  )
}
function ProviderList({ items, config, router }) {
  const { sources, error } = usePVE()
  return (
    <div>
      {items.map((p) => (
        <div className="setup-row" key={p.kind}>
          <strong>{providers[p.kind]}</strong>
          <span>
            {p.status === 'ready'
              ? Object.entries(p.counts || {})
                  .filter(([, v]) => v !== null)
                  .map(([k, v]) => k + ' ' + v)
                  .join(' · ') || tr('Verified')
              : p.secret_id
                ? tr('Needs review')
                : tr('Not configured')}
          </span>
        </div>
      ))}
      <div className="setup-row">
        <strong>Router</strong>
        <span>
          {router
            ? routerName(router) + ' · ' + router.url
            : tr('Not configured')}
        </span>
      </div>
      <div className="setup-row">
        <strong>Proxmox VE</strong>
        <span>
          {error
            ? tr('Needs review')
            : !sources
              ? tr('Loading…')
              : sources
                  .map(
                    (source) =>
                      source.name +
                      (source.stale ? ' ' + tr('· Stale data') : ''),
                  )
                  .join(', ') || tr('Not configured')}
        </span>
      </div>
      <div className="setup-row">
        <strong>{gitName(config)}</strong>
        <span>{gitURL(config) || tr('Not configured')}</span>
      </div>
    </div>
  )
}
function AgentUpdates({ config, save, run }) {
  const [repo, setRepo] = useState(
    config.agent_upstream || 'https://github.com/davide-leva/pilot',
  )
  return (
    <form
      className="agent-repository"
      onSubmit={(e) => {
        e.preventDefault()
        run(
          () => save({ section: 'agent-updates', url: repo.trim() }),
          tr('Repository saved.'),
        )
      }}
    >
      <div className="agent-line">
        <h2>
          <GitBranch size={18} /> {tr('Agent updates')}
        </h2>
        <span className="agent-badge">
          <ShieldCheck size={15} />
          {tr('Manual only')}
        </span>
      </div>
      <small>
        {tr(
          'Use Update all or select an individual agent and confirm.',
        )}
      </small>
      <Field
        label={tr('Repository GitHub Public')}
        name="agent-upstream"
        type="url"
        value={repo}
        onValueChange={setRepo}
      />
      <small>
        {tr(
          'Use a trusted repository. Installing the package takes place with root privileges.',
        )}
      </small>
      <Button type="submit" variant="secondary">
        <Save size={16} /> {tr('Save repository')}
      </Button>
    </form>
  )
}

function Agents({ state, save, config, update, run, editing }) {
  async function generate(address, id) {
    if (address !== config.address) await save({ section: 'agent', address })
    return writeSetup('invitations', { id })
  }
  return (
    <>
      <AgentPanel
        hosts={state.hosts}
        address={config.address}
        generate={generate}
        onRemoved={(id) =>
          update((current) => ({
            ...current,
            hosts: current.hosts.filter((host) => host.agent_id !== id),
          }))
        }
      />
      {editing && <AgentUpdates config={config} save={save} run={run} />}
    </>
  )
}
function ServiceList({ snapshot }) {
  return (
    <div>
      {snapshot.services?.map((s) => (
        <div className="setup-row" key={s.id}>
          <strong>{s.name}</strong>
          <span>
            {s.domain} · {s.status.code}
          </span>
        </div>
      ))}
      {!snapshot.services?.length && (
        <small>{tr('No additional service')}</small>
      )}
    </div>
  )
}
function Monitoring({
  config,
  save,
  run,
  reload,
  snapshot,
  next,
  editing,
  go,
}) {
  const [adding, add] = useState(false)
  const [channel, select] = useState('Telegram')
  const dest = config[channels[channel]]
  function submit(e) {
    e.preventDefault()
    const data = values(e)
    run(
      async () => {
        const result = await save({ section: 'instance', ...data })
        if (!editing) await next(5, false, result.revision)
      },
      editing ? tr('Saved Settings') : '',
    )
  }
  return (
    <>
      <p>
        {tr(
          'Identify this instance and add the services to observe. External alerts are optional.',
        )}
      </p>
      <form id="instance" onSubmit={submit}>
        <Field
          label={tr('Instance name')}
          name="name"
          defaultValue={config.name || 'Pilot'}
        />
        <div className="setup-pair">
          <Field
            label={tr('Public URL')}
            type="url"
            name="url"
            defaultValue={config.url || location.origin}
          />
          <Field
            label={tr('Time zone')}
            name="timezone"
            defaultValue={
              config.timezone ||
              Intl.DateTimeFormat().resolvedOptions().timeZone
            }
          />
        </div>
        {editing && <Button type="submit">{tr('Save instance')}</Button>}
      </form>
      <h2>{tr('Services')}</h2>
      {__PILOT_OLD_IMPORT__ && editing && (
        <LegacyServices
          run={run}
          reload={reload}
          services={snapshot.services || []}
        />
      )}
      <ServiceList snapshot={snapshot} />
      <div className="setup-actions">
        {config.PILOT_PROXY_IP ? (
          <Button variant="secondary" onClick={() => add(true)}>
            {tr('New service')}
          </Button>
        ) : (
          <Button variant="secondary" onClick={() => go(2)}>
            {tr('Configure Proxy to Create Services')}
          </Button>
        )}
        <Button variant="secondary" onClick={() => run(reload)}>
          {tr('Refresh status')}
        </Button>
      </div>
      {adding && (
        <ServiceEditor
          proxyIP={config.PILOT_PROXY_IP}
          item={{}}
          close={() => add(false)}
          refresh={() => run(reload)}
        />
      )}
      <details>
        <summary>{tr('External notifications')}</summary>
        <form
          key={channel}
          onSubmit={(e) => {
            e.preventDefault()
            const data = values(e)
            run(
              () => save({ section: 'channel', channel, ...data }),
              tr('Saved channel'),
            )
          }}
        >
          <Choice
            label={tr('Channel')}
            value={channel}
            select={select}
            choices={{
              Telegram: 'Telegram',
              Gotify: 'Gotify',
              Webhook: 'Webhook',
            }}
          />
          <Field
            label={channel === 'Telegram' ? 'ID chat' : tr('HTTPS URL')}
            name="destination"
            defaultValue={dest || ''}
          />
          <Field
            label="Token"
            name="token"
            type="password"
            autoComplete="off"
          />
          <Button type="submit">{tr('Save channel')}</Button>
        </form>
        {dest && (
          <div className="setup-row">
            <span>
              {channel} · {dest}
            </span>
            <Button
              variant="secondary"
              onClick={() =>
                run(
                  () => writeSetup('test', { channel, destination: dest }),
                  tr('Test sent to') + ' ' + dest,
                )
              }
            >
              {tr('Send test')}
            </Button>
          </div>
        )}
      </details>
    </>
  )
}
function Assistant({ run, save, config, state }) {
  const [provider, select] = useState(
    config.PILOT_AI_ENABLED === '1' ? config.PILOT_AI_PROVIDER : 'off',
  )
  return (
    <>
      <p>
        {tr(
          'MCP, telemetry and access to the console remain separated. You can continue without AI.',
        )}
      </p>
      <form
        key={provider}
        onSubmit={(e) => {
          e.preventDefault()
          const data = values(e)
          run(
            () => save({ section: 'assistant', provider, ...data }),
            tr('Configuration saved'),
          )
        }}
      >
        <Choice
          label={tr('Assistant')}
          choices={{
            off: tr('Disabled'),
            guided: tr('Guided responses'),
            ollama: 'Ollama',
            openai: 'OpenAI',
          }}
          value={provider}
          select={select}
        />
        {provider === 'ollama' && (
          <Field
            name="url"
            type="url"
            label={tr('Ollama address')}
            placeholder="https://ollama.example.com"
            defaultValue={config.PILOT_OLLAMA_URL || ''}
          />
        )}
        {['openai', 'ollama'].includes(provider) && (
          <Field
            label={tr('Model')}
            name="model"
            defaultValue={config.PILOT_AI_MODEL || ''}
          />
        )}
        {provider === 'openai' && (
          <>
            <Field
              name="token"
              label={tr('API key')}
              type="password"
              autoComplete="off"
            />
            <Field
              name="limit"
              label={tr('Limit per request in cents')}
              type="number"
              min="1"
              defaultValue={config.PILOT_AI_MAX_CENTS}
            />
            <div className="setup-pair">
              {['input', 'output'].map((k) => (
                <Field
                  key={k}
                  name={k + 'Rate'}
                  label={tr('Centesimi per million token') + ' ' + k}
                  type="number"
                  min="1"
                  defaultValue={
                    config['PILOT_AI_' + k.toUpperCase() + '_CENTS_PER_MILLION']
                  }
                />
              ))}
            </div>
            <small>
              {tr(
                'The verification only reads the metadata of the model. The chat requests consume tokens at the rates of the provider.',
              )}
            </small>
          </>
        )}
        <Button type="submit">
          {['off', 'guided'].includes(provider)
            ? tr('Save choice')
            : tr('Verify and save')}
        </Button>
      </form>
      {state.ai_limits?.length > 0 && (
        <details>
          <summary>{tr('Limit of AI interventions')}</summary>
          <form
            key={state.revision}
            onSubmit={(e) => {
              e.preventDefault()
              const limits = values(e)
              run(
                () => save({ section: 'assistant-limits', limits }),
                tr('Saved Limits'),
              )
            }}
          >
            <p>
              {tr(
                'Corrective checks consume calls and budgets. The limits of commands apply to the shared shell.',
              )}
            </p>
            <div className="setup-pair">
              {state.ai_limits.map((limit) => (
                <Field
                  key={limit.key}
                  name={limit.key}
                  type="number"
                  label={limit.label}
                  min={limit.min}
                  max={limit.max}
                  defaultValue={limit.value}
                />
              ))}
            </div>
            <Button type="submit">{tr('Save limits')}</Button>
          </form>
        </details>
      )}
      <small>
        {tr('Configuration saved ·')}{' '}
        {config.PILOT_AI_ENABLED === '1'
          ? config.PILOT_AI_PROVIDER + ' ' + config.PILOT_AI_MODEL
          : tr('Disabled')}
      </small>
    </>
  )
}
function Summary({ config, items, state, snapshot, go }) {
  return (
    <>
      <p>
        {config.name} · {config.url} · {config.timezone}
      </p>
      {[2, 3, 4, 5].map((n) => (
        <section key={n}>
          <div className="setup-row">
            <h2>
              {steps[n - 1]} {state.deferred.includes(n) && tr('· Postponed')}
            </h2>
            <Button variant="secondary" onClick={() => go(n)}>
              {tr('Edit')}
            </Button>
          </div>
          {n === 2 ? (
            <ProviderList items={items} config={config} router={state.router} />
          ) : n === 3 ? (
            <HostList hosts={state.hosts} />
          ) : n === 4 ? (
            <>
              <ServiceList snapshot={snapshot} />
              <small>
                {Object.keys(channels)
                  .filter((k) => config[channels[k]])
                  .join(', ') || tr('No external channel')}
              </small>
            </>
          ) : (
            <p>
              {config.PILOT_AI_ENABLED === '1'
                ? config.PILOT_AI_PROVIDER + ' ' + config.PILOT_AI_MODEL
                : tr('Disabled')}
            </p>
          )}
        </section>
      ))}
    </>
  )
}
export function Setup({ state, update, logout, onLogin }) {
  const editing = state.step === 7
  const labels = editing
    ? [...steps.slice(0, 5), tr('Backup and restore')]
    : steps
  const [tab, select] = useState(() =>
    location.hash === '#/settings/assistant'
      ? 5
      : location.hash === '#/settings/agent'
        ? 3
        : 2,
  )
  const step = editing ? tab : state.initial ? 1 : state.step
  const [error, fail] = useState('')
  const [notice, notify] = useState('')
  const [busy, wait] = useState(false)
  const [items, setItems] = useState([])
  const [snapshot, setSnapshot] = useState({})
  const config = state.settings || {}
  async function run(fn, message = '') {
    if (busy) return
    wait(true)
    fail('')
    notify('')
    try {
      await fn()
      notify(message)
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  async function reload() {
    const [list, data] = await Promise.all([providerList(), monitorSnapshot()])
    setItems(list)
    setSnapshot(data)
    return list
  }
  useEffect(() => {
    if (step === 1 || (editing && step === 6)) return
    let live = true
    const refresh = async () => {
      try {
        if (step === 3 || step === 6) {
          const fresh = await readSetup(true)
          if (live)
            update((old) =>
              old.revision === fresh.revision
                ? { ...old, hosts: fresh.hosts }
                : old,
            )
        }
        if ([2, 4, 6].includes(step)) await reload()
      } catch (e) {
        if (live) fail(e.message)
      }
    }
    refresh()
    const timer = setInterval(refresh, step === 3 ? 3000 : 10000)
    return () => {
      live = false
      clearInterval(timer)
    }
  }, [step, editing])
  async function save(data) {
    const result = await writeSetup('options', {
      revision: state.revision,
      ...data,
    })
    update(result)
    return result
  }
  async function next(n, skip = false, revision = state.revision) {
    const data = await writeSetup('', { next: n, skip, revision })
    if (n === 7) location.hash = '/dashboard'
    update(data)
    window.scrollTo(0, 0)
  }
  function go(n, skip = false) {
    if (editing) {
      select(n)
      fail('')
      notify('')
    } else run(() => next(n, skip))
  }
  const props = {
    state,
    config,
    save,
    run,
    reload,
    items,
    snapshot,
    update,
    next,
    editing,
    go,
    onLogin,
  }
  return (
    <main className="wrap setup">
      <div className="setup-title">
        <strong>
          <ShieldCheck />
          {editing ? tr('Settings') : tr('Initial configuration')}
        </strong>
        {(editing || step === 1) && (
          <div className="setup-language">
            <label htmlFor="pilot-language">{tr('Language')}</label>
            <select
              id="pilot-language"
              disabled={busy}
              value={language}
              onChange={(event) => changeLanguage(event.target.value)}
            >
              {Object.entries(languages).map(([code, item]) => (
                <option key={code} value={code} lang={code}>
                  {item.name}
                </option>
              ))}
            </select>
          </div>
        )}
        {!editing && step > 1 && (
          <Button variant="secondary" onClick={logout}>
            {tr('Exit and resume later')}
          </Button>
        )}
      </div>
      <div className="setup-layout panel">
        <ol aria-label={tr('Steps')}>
          {labels.map((label, i) => {
            const n = i + 1
            const done = !editing && n < step
            return (
              <li key={n} aria-current={step === n ? 'step' : undefined}>
                <button
                  disabled={busy || (!editing && (!done || n === 1))}
                  onClick={() => go(n)}
                >
                  <span>
                    {state.deferred?.includes(n) ? (
                      <Clock />
                    ) : done ? (
                      <Check />
                    ) : (
                      n
                    )}
                  </span>
                  {label}
                </button>
              </li>
            )
          })}
        </ol>
        <fieldset disabled={busy} key={step}>
          <small>
            {editing
              ? 'Pilot'
              : tr('Step {step} of {total}', {
                  step,
                  total: steps.length,
                })}
          </small>
          <h1>{labels[step - 1]}</h1>
          {step === 1 ? (
            editing ? (
              <Security {...props} />
            ) : (
              <Admin {...props} />
            )
          ) : step === 2 ? (
            <Providers {...props} />
          ) : step === 3 ? (
            <Agents {...props} />
          ) : step === 4 ? (
            <Monitoring {...props} />
          ) : step === 5 ? (
            <Assistant {...props} />
          ) : editing ? (
            <Backup Field={Field} logout={logout} wait={wait} />
          ) : (
            <Summary {...props} />
          )}
          {error && <Alert tone="danger">{error}</Alert>}
          {notice && (
            <p role="status" className="setup-ok">
              {notice}
            </p>
          )}
          {!editing && step > 1 && (
            <div className="setup-actions setup-nav">
              {step > 2 && (
                <Button variant="secondary" onClick={() => go(step - 1)}>
                  {tr('Back')}
                </Button>
              )}
              {[2, 5].includes(step) && (
                <Button variant="secondary" onClick={() => go(step + 1, true)}>
                  {tr('Set up later')}
                </Button>
              )}
              {step === 4 ? (
                <Button type="submit" form="instance">
                  {tr('Continue')} <ChevronRight />
                </Button>
              ) : (
                <Button
                  disabled={
                    (step === 3 || step === 6) &&
                    !state.hosts.some((h) => h.online)
                  }
                  onClick={() => go(step + 1)}
                >
                  {step === 6 ? tr('Open dashboard') : tr('Continue')}
                  <ChevronRight />
                </Button>
              )}
            </div>
          )}
        </fieldset>
      </div>
    </main>
  )
}
