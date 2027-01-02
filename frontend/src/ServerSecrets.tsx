import { providerNames as providers } from './providers.ts'
import { tr, locale } from './i18n.ts'
import React, { useEffect, useState } from 'react'
import {
  Alert,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import {
  KeyRound,
  Search,
  Check,
  ChevronRight,
  Plus,
  RefreshCw,
  Copy,
  Link2,
  RotateCw,
  Trash2,
} from 'lucide-react'
import { Picker } from './Picker'
import { secretList, secretTargets, changeSecret } from './api'
import './secrets.css'

const labels = {
  create: tr('New secret'),
  rotate: tr('Rotate secret'),
  bind: tr('Link secret'),
  unbind: tr('Remove association'),
  delete: tr('Delete secret'),
}
const events = {
  create: tr('Creation'),
  rotate: tr('Rotation'),
  bind: tr('Association'),
  unbind: tr('Removing association'),
  delete: tr('Deletion'),
}
const date = (v) => new Date(v).toLocaleString(locale)
const targetName = (b) =>
  [b.hostname + ' #' + b.env_id, b.stack, b.service || tr('Full stack')].join(
    ' · ',
  )
const destination = ({ env_id, stack, service, variable }) => ({
  env_id,
  stack,
  service,
  variable,
})
function choices(rows) {
  const targets = new Map()
  for (const row of rows) {
    for (const service of new Set(['', row.service])) {
      const key = JSON.stringify([row.env_id, row.stack, service])
      targets.set(key, { ...row, service })
    }
  }
  return [...targets.values()]
}

export function SecretEditor({
  action,
  item,
  binding,
  close,
  saved,
  fixedRef,
}) {
  const [targets, setTargets] = useState(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [selected, select] = useState('')
  const writes = action === 'create' || action === 'rotate'
  useEffect(() => {
    if (action !== 'bind') return
    let active = true
    secretTargets()
      .then((rows) => {
        if (active) setTargets(choices(rows))
      })
      .catch((e) => {
        if (active) setError(e.message)
      })
    return () => {
      active = false
    }
  }, [action])
  async function submit(e) {
    e.preventDefault()
    if (busy) return
    const form = e.currentTarget
    if (!form.checkValidity())
      return setError(tr('Check the required fields and data format.'))
    const data = new FormData(form)
    const fields: {
      ref?: string
      value?: string
      binding?: ReturnType<typeof destination>
    } = {}
    if (action === 'create')
      fields.ref =
        fixedRef ||
        'secret://' +
          String(data.get('scope')).trim() +
          '/' +
          String(data.get('name')).trim()
    if (writes) {
      fields.value = String(data.get('value'))
      form.elements.namedItem('value').value = ''
    }
    if (action === 'bind')
      fields.binding = destination({
        ...targets[Number(selected)],
        variable: data.get('variable'),
      })
    if (action === 'unbind') fields.binding = destination(binding)
    setBusy(true)
    setError('')
    try {
      await changeSecret(action, item, fields)
      saved()
    } catch (err) {
      setError(err.message)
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
        <DialogTitle>{labels[action]}</DialogTitle>
        <DialogDescription>
          {action === 'create'
            ? tr(
                'The reference is visible in the posters. Enter sensitive data only in the Value field.',
              )
            : item.ref + ' · v' + item.version}
        </DialogDescription>
        <form
          noValidate
          onSubmit={submit}
          className="secret-form"
          autoComplete="off"
        >
          {action === 'create' && fixedRef && <code>{fixedRef}</code>}
          {action === 'create' && !fixedRef && (
            <>
              <label>
                {tr('Scope')}
                <input
                  className="avel-input"
                  required
                  name="scope"
                  maxLength={63}
                  placeholder="studio"
                  pattern="[a-zA-Z0-9_][a-zA-Z0-9_.\-]*"
                />
              </label>
              <label>
                {tr('Name')}
                <input
                  className="avel-input"
                  required
                  name="name"
                  maxLength={127}
                  placeholder="database"
                  pattern="[a-zA-Z0-9_][a-zA-Z0-9_.\-]*"
                />
              </label>
            </>
          )}
          {action === 'rotate' && (
            <>
              <p>
                {tr(
                  'The previous version will be replaced. Associations remain valid and containers running do not change.',
                )}
              </p>
              {item.bindings.map((b) => (
                <small key={JSON.stringify(b)}>
                  {targetName(b)} · {b.variable}
                </small>
              ))}
            </>
          )}
          {writes && (
            <label>
              {action === 'create' ? tr('Value') : tr('New value')}
              <input
                className="avel-input"
                required
                name="value"
                type="password"
                autoComplete="new-password"
                maxLength={4096}
              />
            </label>
          )}
          {action === 'bind' && (
            <>
              <p>
                {tr('The connection will be usable by future deployments.')}
              </p>
              {targets?.length ? (
                <>
                  <label>
                    {tr('Destination')}
                    <Picker
                      aria-label={tr('Destination')}
                      value={selected}
                      onValueChange={select}
                      options={targets.map((b, i) => [
                        String(i),
                        targetName(b),
                      ])}
                    />
                  </label>
                  <label>
                    {tr('Variable')}
                    <input
                      className="avel-input"
                      name="variable"
                      placeholder="DATABASE_URL"
                      required
                      pattern="[A-Z_][A-Z0-9_]*"
                      maxLength={128}
                    />
                  </label>
                </>
              ) : (
                <p>
                  {targets
                    ? tr('No stack available. Check the Docker inventory.')
                    : tr('Loading destinations…')}
                </p>
              )}
            </>
          )}
          {action === 'unbind' && (
            <p>
              {tr('Remove the link to')} {binding.variable} {tr('for')}{' '}
              {targetName(binding)}?
            </p>
          )}
          {action === 'delete' && (
            <p>
              {tr(
                'The encrypted value will be eliminated definitively. Only audit metadata will remain.',
              )}
            </p>
          )}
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
            <Button
              type="submit"
              disabled={busy || (action === 'bind' && selected === '')}
            >
              {action === 'create'
                ? tr('Save secret')
                : action === 'rotate'
                  ? tr('Confirm rotation')
                  : labels[action]}
            </Button>
          </footer>
        </form>
      </DialogContent>
    </Dialog>
  )
}

const systemSecrets = {
  'secret://pilot/gitlab': { name: 'GitLab', href: '#/settings/gitlab' },
  'secret://pilot/gitea': { name: 'Gitea', href: '#/settings/gitea' },
  'secret://pilot/openai': { name: 'OpenAI', href: '#/settings/assistant' },
}

function integration(item) {
  if (item.providers?.includes('pve'))
    return { name: 'Proxmox VE', href: '#/settings/pve' }
  return systemSecrets[item.ref]
}

function providerNames(item) {
  const system = integration(item)
  if (system) return [system.name]
  return (item.providers || []).map((kind) =>
    providers[kind] ?? kind,
  )
}

export function ServerSecrets({ embedded = false }) {
  const Wrapper = embedded ? 'div' : 'main'
  const [items, setItems] = useState(null)
  const [version, refresh] = useState(0)
  const [editing, edit] = useState(null)
  const [error, setError] = useState('')
  const [copied, copy] = useState('')
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(null)
  const term = query.trim().toLowerCase()
  const visible = (items || []).filter(
    (item) =>
      !term ||
      [
        item.ref,
        ...providerNames(item),
        ...item.bindings.map((b) => targetName(b) + ' ' + b.variable),
      ].some((value) => value.toLowerCase().includes(term)),
  )
  useEffect(() => {
    if (!copied) return
    const reset = setTimeout(() => copy(''), 1800)
    return () => clearTimeout(reset)
  }, [copied])
  useEffect(() => {
    let active = true
    setError('')
    secretList()
      .then((rows) => {
        if (active) setItems(rows)
      })
      .catch((e) => {
        if (active) setError(e.message)
      })
    return () => {
      active = false
    }
  }, [version])
  const reload = () => refresh((v) => v + 1)
  async function copyRef(item) {
    try {
      await navigator.clipboard.writeText(item.ref)
      copy(item.id)
    } catch {
      setError(tr('Copy the reference by selecting the text.'))
    }
  }
  return (
    <Wrapper className={embedded ? 'secret-page' : 'wrap secret-page'}>
      {!embedded && <h1>Secrets</h1>}
      <div className="heading">
        <div className="secret-tools">
          <label>
            <Search />
            <input
              type="search"
              aria-label={tr('Search secrets')}
              placeholder={tr('Search for secret, host or service')}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </label>
          {!!items?.length && (
            <small>
              {visible.length} {tr('of')} {items.length}
            </small>
          )}
        </div>
        <div className="actions">
          <Button
            variant="secondary"
            aria-label={tr('Refresh list')}
            onClick={reload}
          >
            <RefreshCw />
          </Button>
          <Button onClick={() => edit({ action: 'create' })}>
            <Plus />
            {tr('New secret')}
          </Button>
        </div>
      </div>
      {error && <Alert tone="danger">{error}</Alert>}
      {!items && !error && <p>{tr('Loading…')}</p>}
      {items?.length === 0 && (
        <section className="panel secret-card">
          <h2>
            <KeyRound />
            {tr('No secret.')}
          </h2>
          <p>
            {tr('Create a reference as')} <code>secret://studio/database</code>{' '}
            {tr('and associate it with a stack or a Compose service.')}
          </p>
        </section>
      )}
      {!!items?.length && (
        <section className="panel secret-list" aria-label={tr('Secret list')}>
          <div className="secret-row secret-columns" aria-hidden="true">
            <span>{tr('Reference')}</span>
            <span>{tr('Destination')}</span>
            <span>{tr('Modified')}</span>
            <span>{tr('Actions')}</span>
          </div>
          {!visible.length && (
            <p className="secret-empty">
              {tr('No secret matches the search.')}
            </p>
          )}
          {visible.map((item) => {
            const expanded = open === item.id
            const providers = providerNames(item)
            const destinations = [
              ...providers,
              ...item.bindings.map((b) =>
                [b.stack, b.service].filter(Boolean).join(' / '),
              ),
            ]
            const bound = !!(item.bindings.length || item.providers?.length)
            const system = integration(item)
            const ref = item.ref.replace(/^secret:\/\//, '')
            return (
              <article key={item.id}>
                <div className="secret-row">
                  <button
                    className="secret-reference"
                    aria-expanded={expanded}
                    aria-controls={'secret-' + item.id}
                    onClick={() => setOpen(expanded ? null : item.id)}
                    title={item.ref}
                  >
                    <ChevronRight />
                    <code>{ref}</code>
                    <Badge tone="neutral">v{item.version}</Badge>
                  </button>
                  <span className="secret-target">
                    {destinations[0] || <small>{tr('No association')}</small>}
                    {destinations.length > 1 && (
                      <Badge tone="neutral">+{destinations.length - 1}</Badge>
                    )}
                  </span>
                  <time
                    dateTime={item.updated_at}
                    title={date(item.updated_at)}
                  >
                    {new Date(item.updated_at).toLocaleDateString(locale)}
                  </time>
                  <div className="secret-actions">
                    <Button
                      variant="ghost"
                      title={
                        copied === item.id ? tr('Copied') : tr('Reference copy')
                      }
                      aria-label={tr('Reference copy') + ' ' + ref}
                      onClick={() => copyRef(item)}
                    >
                      {copied === item.id ? <Check /> : <Copy />}
                    </Button>
                    <Button
                      variant="ghost"
                      title={tr('Rotate secret')}
                      aria-label={tr('Rotate') + ' ' + ref}
                      onClick={() => edit({ action: 'rotate', item })}
                    >
                      <RotateCw />
                    </Button>
                    {!system && (
                      <Button
                        variant="ghost"
                        aria-label={tr('Link') + ' ' + ref}
                        title={tr('Link')}
                        onClick={() => edit({ action: 'bind', item })}
                      >
                        <Link2 />
                      </Button>
                    )}
                  </div>
                </div>
                <div id={'secret-' + item.id} hidden={!expanded}>
                  {expanded && (
                    <div className="secret-detail">
                      <div>
                        <h3>
                          <code>{item.ref}</code>
                        </h3>
                        {providers.map((name) => (
                          <a
                            key={name}
                            href={system?.href || '#/settings'}
                            className="host-link"
                          >
                            {name} ·{' '}
                            {system
                              ? tr('Open Settings')
                              : tr('Manage providers')}
                          </a>
                        ))}
                        {item.bindings.map((b) => (
                          <div
                            className="secret-destination"
                            key={JSON.stringify(b)}
                          >
                            <span>
                              {targetName(b)} · <code>{b.variable}</code>
                            </span>
                            <Button
                              variant="ghost"
                              onClick={() =>
                                edit({ action: 'unbind', item, binding: b })
                              }
                            >
                              {tr('Disconnect')}
                            </Button>
                          </div>
                        ))}
                        {!destinations.length && (
                          <p>{tr('No associated destination.')}</p>
                        )}
                      </div>
                      <div>
                        <h3>{tr('History [timeline]')}</h3>
                        {item.events.map((ev, i) => (
                          <p key={i}>
                            {events[ev.action]} · v{ev.version} · {ev.username}{' '}
                            · {date(ev.occurred_at)}
                          </p>
                        ))}
                        {!item.events.length && <p>{tr('No event.')}</p>}
                      </div>
                      <Button
                        variant="ghost"
                        disabled={bound}
                        title={
                          bound
                            ? tr('Disconnect all destinations first')
                            : tr('Delete secret')
                        }
                        onClick={() => edit({ action: 'delete', item })}
                      >
                        <Trash2 />
                        {tr('Delete')}
                      </Button>
                    </div>
                  )}
                </div>
              </article>
            )
          })}
        </section>
      )}
      {editing && (
        <SecretEditor
          {...editing}
          close={() => edit(null)}
          saved={() => {
            edit(null)
            reload()
          }}
        />
      )}
    </Wrapper>
  )
}
