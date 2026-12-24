import React, { useEffect, useState } from 'react'
import { Alert, Button, Input, FormField } from '@avel/ui'
import {
  Check,
  ChevronRight,
  Clock,
  ShieldCheck,
  Cloud,
  Waypoints,
  GitBranch,
} from 'lucide-react'
import { readSetup, writeSetup, providerList, monitorSnapshot } from './api'
import { Picker } from './Picker'
import { ServiceEditor } from './Catalog'
import { AgentPanel, HostList } from './AgentPanel'
import './setup.css'

const steps = [
  'Amministratore',
  'Provider',
  'Agent',
  'Monitoraggio',
  'Assistente',
  'Riepilogo',
]
const providers = {
  cloudflare: 'Cloudflare',
  npm: 'Nginx Proxy Manager',
  gitea: 'Gitea',
}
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
function Admin({ run, onLogin }) {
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
        throw Error('Le password non coincidono.')
      const { token } = await writeSetup('admin', {
        code: code.trim(),
        password: data.password,
        otp: data.otp,
      })
      sessionStorage.setItem('pilot.session', token)
      onLogin()
    })
  }
  return (
    <form onSubmit={submit}>
      {!key ? (
        <>
          <p>
            Apri un terminale nella cartella di Pilot ed esegui il comando. Il
            codice dura dieci minuti e si può usare una sola volta.
          </p>
          <code>make setup-code</code>
          <Field
            label="Codice di installazione"
            name="code"
            type="password"
            autoComplete="off"
            value={code}
            onValueChange={setCode}
          />
          <Button type="submit">Verifica codice</Button>
        </>
      ) : (
        <>
          <p>
            Crea la password di <strong>admin</strong>. Usa da 12 a 72 byte.
          </p>
          <div className="setup-pair">
            <Field
              label="Password"
              name="password"
              type="password"
              minLength={12}
              autoComplete="new-password"
            />
            <Field
              label="Ripeti password"
              name="repeat"
              type="password"
              autoComplete="new-password"
            />
          </div>
          <h2>Autenticazione a due fattori</h2>
          <p>
            Scansiona il QR con l’app di autenticazione oppure inserisci la
            chiave manuale (TOTP, 30 secondi).
          </p>
          <img
            width="200"
            height="200"
            style={{ alignSelf: 'center' }}
            alt="Codice QR per l’app di autenticazione"
            src={'data:image/png;base64,' + key.qr}
          />
          <code data-seed>{key.seed}</code>
          <Field
            label="Codice a 6 cifre"
            name="otp"
            inputMode="numeric"
            pattern="[0-9]{6}"
            autoComplete="one-time-code"
          />
          <h2>Codici di recupero</h2>
          <p>
            Conservali in un luogo sicuro. Ciascuno sostituisce il codice
            dell’app per un solo accesso.
          </p>
          <div className="setup-pair">
            {key.recovery.map((c) => (
              <code key={c}>{c}</code>
            ))}
          </div>
          <label>
            <input required type="checkbox" /> Ho salvato i codici di recupero
          </label>
          <div className="setup-actions">
            <Button
              variant="secondary"
              type="button"
              onClick={() => setKey(null)}
            >
              Indietro
            </Button>
            <Button type="submit">Crea amministratore</Button>
          </div>
        </>
      )}
    </form>
  )
}

const descriptions = {
  cloudflare: 'Record DNS',
  npm: 'Proxy, certificati e reindirizzamenti',
  gitea: 'Repository Git',
}
function Providers(props) {
  const [active, pick] = useState(() => {
    const target = location.hash.split('/')[2]
    return props.editing && Object.hasOwn(providers, target) ? target : null
  })
  return (
    <>
      <p>
        Apri solo i provider che vuoi collegare. Puoi aggiungere gli altri in
        seguito da Impostazioni.
      </p>
      {Object.entries(providers).map(([kind, title]) => {
        const item = props.items.find((p) => p.kind === kind)
        const connected =
          kind === 'gitea'
            ? props.config.PILOT_GITEA_URL
            : item?.status === 'ready'
        const expanded = active === kind
        const Icon = { cloudflare: Cloud, npm: Waypoints, gitea: GitBranch }[
          kind
        ]
        return (
          <section className="setup-provider" key={kind}>
            <button
              className="setup-provider-head"
              aria-expanded={expanded}
              type="button"
              onClick={() => pick(expanded ? null : kind)}
            >
              <Icon />
              <span>
                <strong>{title}</strong>
                <small>{descriptions[kind]}</small>
              </span>
              <span className={connected ? 'setup-ok' : ''}>
                {connected
                  ? 'Collegato'
                  : item?.secret_id
                    ? 'Da verificare'
                    : 'Collega'}
              </span>
              <ChevronRight />
            </button>
            {expanded && (
              <ProviderForm
                {...props}
                kind={kind}
                item={item}
                close={() => pick(null)}
              />
            )}
          </section>
        )
      })}
    </>
  )
}
function ProviderForm({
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
  const [npmURL, setNpmURL] = useState(item?.endpoint || '')
  function submit(e) {
    e.preventDefault()
    const data = values(e)
    run(async () => {
      if (kind === 'gitea') await save({ section: kind, ...data })
      else {
        const result = await writeSetup('provider-check', {
          kind,
          ...data,
          revision: state.revision,
          providerRevision: item?.revision || '',
        })
        update(result)
      }
      await reload()
      close()
    }, '')
  }
  return (
    <form onSubmit={submit}>
      {kind === 'cloudflare' ? (
        <>
          <Field
            label="Zona DNS Cloudflare"
            name="zone"
            placeholder="example.com"
            defaultValue={item?.zone || ''}
            readOnly={!!item?.zone}
            autoCapitalize="none"
            spellCheck={false}
          />
          <Field
            label="Token API Cloudflare"
            name="token"
            type="password"
            autoComplete="off"
          />
          <small>
            Inserisci il nome della zona senza https:// e un token API con Zone
            Read e DNS Read per quella zona.
          </small>
        </>
      ) : kind === 'npm' ? (
        <>
          <Field
            name="url"
            type="url"
            label="URL del pannello Nginx Proxy Manager"
            placeholder="http://192.168.1.10:81"
            value={item?.secret_id ? item.endpoint : npmURL}
            readOnly={!!item?.secret_id}
            onValueChange={setNpmURL}
          />
          <Field
            label="Email Nginx Proxy Manager"
            name="email"
            type="email"
            autoComplete="username"
          />
          <Field
            label="Password Nginx Proxy Manager"
            name="password"
            type="password"
            autoComplete="current-password"
          />
          <small>
            Usa le stesse credenziali del pannello NPM. Pilot non salva la
            password.
          </small>
          {/^http:/i.test(item?.secret_id ? item.endpoint : npmURL) && (
            <Alert tone="warning">
              Su HTTP email e password viaggiano in chiaro. Usa una rete fidata.
            </Alert>
          )}
        </>
      ) : (
        <>
          <Field
            label="URL Gitea"
            name="url"
            type="url"
            defaultValue={config.PILOT_GITEA_URL || ''}
            placeholder="https://git.example.com"
          />
          <Field
            label="Token di lettura Gitea"
            name="token"
            type="password"
            autoComplete="off"
          />
          <small>
            Pilot verifica l’elenco dei repository. Potrai scegliere i progetti
            da Deployment.
          </small>
        </>
      )}
      <Button type="submit">Verifica e collega</Button>
    </form>
  )
}
function ProviderList({ items, config }) {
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
                  .join(' · ') || 'Verificato'
              : p.secret_id
                ? 'Da verificare'
                : 'Non configurato'}
          </span>
        </div>
      ))}
      <div className="setup-row">
        <strong>Gitea</strong>
        <span>{config.PILOT_GITEA_URL || 'Non configurato'}</span>
      </div>
    </div>
  )
}
function Agents({ state, save, config }) {
  async function generate(address, id) {
    if (address !== config.address) await save({ section: 'agent', address })
    return writeSetup('invitations', { id })
  }
  return (
    <AgentPanel
      hosts={state.hosts}
      address={config.address}
      generate={generate}
    />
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
      {!snapshot.services?.length && <small>Nessun servizio aggiunto</small>}
    </div>
  )
}
function Monitoring({ config, save, run, reload, snapshot, next, editing }) {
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
      editing ? 'Impostazioni salvate' : '',
    )
  }
  return (
    <>
      <p>
        Identifica questa istanza e aggiungi i servizi da osservare. Gli avvisi
        esterni sono facoltativi.
      </p>
      <form id="instance" onSubmit={submit}>
        <Field
          label="Nome istanza"
          name="name"
          defaultValue={config.name || 'Pilot'}
        />
        <div className="setup-pair">
          <Field
            label="URL pubblico"
            type="url"
            name="url"
            defaultValue={config.url || location.origin}
          />
          <Field
            label="Fuso orario"
            name="timezone"
            defaultValue={
              config.timezone ||
              Intl.DateTimeFormat().resolvedOptions().timeZone
            }
          />
        </div>
        {editing && <Button type="submit">Salva istanza</Button>}
      </form>
      <h2>Servizi</h2>
      <ServiceList snapshot={snapshot} />
      <div className="setup-actions">
        <Button variant="secondary" onClick={() => add(true)}>
          Nuovo servizio
        </Button>
        <Button variant="secondary" onClick={() => run(reload)}>
          Aggiorna stati
        </Button>
      </div>
      {adding && (
        <ServiceEditor
          item={{}}
          close={() => add(false)}
          refresh={() => run(reload)}
        />
      )}
      <details>
        <summary>Notifiche esterne</summary>
        <form
          key={channel}
          onSubmit={(e) => {
            e.preventDefault()
            const data = values(e)
            run(
              () => save({ section: 'channel', channel, ...data }),
              'Canale salvato',
            )
          }}
        >
          <Choice
            label="Canale"
            value={channel}
            select={select}
            choices={{
              Telegram: 'Telegram',
              Gotify: 'Gotify',
              Webhook: 'Webhook',
            }}
          />
          <Field
            label={channel === 'Telegram' ? 'ID chat' : 'URL HTTPS'}
            name="destination"
            defaultValue={dest || ''}
          />
          <Field
            label="Token"
            name="token"
            type="password"
            autoComplete="off"
          />
          <Button type="submit">Salva canale</Button>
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
                  'Prova inviata a ' + dest,
                )
              }
            >
              Invia prova
            </Button>
          </div>
        )}
      </details>
    </>
  )
}
function Assistant({ run, save, config }) {
  const [provider, select] = useState(
    config.PILOT_AI_ENABLED === '1' ? config.PILOT_AI_PROVIDER : 'off',
  )
  return (
    <>
      <p>
        L’assistente parte in sola lettura. MCP, telemetria e accesso alla
        console restano separati. Puoi proseguire senza AI.
      </p>
      <form
        key={provider}
        onSubmit={(e) => {
          e.preventDefault()
          const data = values(e)
          run(
            () => save({ section: 'assistant', provider, ...data }),
            'Configurazione salvata',
          )
        }}
      >
        <Choice
          label="Assistente"
          choices={{
            off: 'Disattivato',
            guided: 'Risposte guidate',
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
            label="Indirizzo Ollama"
            placeholder="https://ollama.example.com"
            defaultValue={config.PILOT_OLLAMA_URL || ''}
          />
        )}
        {['openai', 'ollama'].includes(provider) && (
          <Field
            label="Modello"
            name="model"
            defaultValue={config.PILOT_AI_MODEL || ''}
          />
        )}
        {provider === 'openai' && (
          <>
            <Field
              name="token"
              label="Chiave API"
              type="password"
              autoComplete="off"
            />
            <Field
              name="limit"
              label="Limite per richiesta in centesimi"
              type="number"
              min="1"
              defaultValue={config.PILOT_AI_MAX_CENTS}
            />
            <div className="setup-pair">
              {['input', 'output'].map((k) => (
                <Field
                  key={k}
                  name={k + 'Rate'}
                  label={'Centesimi per milione di token ' + k}
                  type="number"
                  min="1"
                  defaultValue={
                    config['PILOT_AI_' + k.toUpperCase() + '_CENTS_PER_MILLION']
                  }
                />
              ))}
            </div>
            <small>
              La verifica legge solo i metadati del modello. Le richieste in
              chat consumano token alle tariffe del provider.
            </small>
          </>
        )}
        <Button type="submit">
          {['off', 'guided'].includes(provider)
            ? 'Salva scelta'
            : 'Verifica e salva'}
        </Button>
      </form>
      <small>
        Configurazione salvata ·{' '}
        {config.PILOT_AI_ENABLED === '1'
          ? config.PILOT_AI_PROVIDER + ' ' + config.PILOT_AI_MODEL
          : 'Disattivato'}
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
              {steps[n - 1]} {state.deferred.includes(n) && '· Rimandato'}
            </h2>
            <Button variant="secondary" onClick={() => go(n)}>
              Modifica
            </Button>
          </div>
          {n === 2 ? (
            <ProviderList items={items} config={config} />
          ) : n === 3 ? (
            <HostList hosts={state.hosts} />
          ) : n === 4 ? (
            <>
              <ServiceList snapshot={snapshot} />
              <small>
                {Object.keys(channels)
                  .filter((k) => config[channels[k]])
                  .join(', ') || 'Nessun canale esterno'}
              </small>
            </>
          ) : (
            <p>
              {config.PILOT_AI_ENABLED === '1'
                ? config.PILOT_AI_PROVIDER + ' ' + config.PILOT_AI_MODEL
                : 'Disattivato'}
            </p>
          )}
        </section>
      ))}
    </>
  )
}
export function Setup({ state, update, logout, onLogin }) {
  const editing = state.step === 7
  const [tab, select] = useState(2)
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
    if (step === 1) return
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
  }, [step])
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
    <main className="setup">
      <div className="setup-title">
        <strong>
          <ShieldCheck />
          {editing ? 'Impostazioni' : 'Configurazione iniziale'}
        </strong>
        {!editing && step > 1 && (
          <Button variant="secondary" onClick={logout}>
            Esci e riprendi più tardi
          </Button>
        )}
      </div>
      <div className="setup-layout panel">
        <ol aria-label="Passaggi">
          {steps.map((label, i) => {
            const n = i + 1
            if (editing && (n === 1 || n === 6)) return null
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
          <small>{editing ? 'Pilot' : 'Passaggio ' + step + ' di 6'}</small>
          <h1>{steps[step - 1]}</h1>
          {step === 1 ? (
            <Admin {...props} />
          ) : step === 2 ? (
            <Providers {...props} />
          ) : step === 3 ? (
            <Agents {...props} />
          ) : step === 4 ? (
            <Monitoring {...props} />
          ) : step === 5 ? (
            <Assistant {...props} />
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
                  Indietro
                </Button>
              )}
              {[2, 5].includes(step) && (
                <Button variant="secondary" onClick={() => go(step + 1, true)}>
                  Configura più tardi
                </Button>
              )}
              {step === 4 ? (
                <Button type="submit" form="instance">
                  Continua <ChevronRight />
                </Button>
              ) : (
                <Button
                  disabled={
                    (step === 3 || step === 6) &&
                    !state.hosts.some((h) => h.online)
                  }
                  onClick={() => go(step + 1)}
                >
                  {step === 6 ? 'Apri dashboard' : 'Continua'}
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
