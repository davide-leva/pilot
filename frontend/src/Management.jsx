import { Picker } from './Picker'
import React, { useState, useEffect } from 'react'
import { Badge, Button, Alert } from '@avel/ui'
import {
  GitBranch,
  KeyRound,
  Plus,
  Lock,
  ArrowRight,
  ShieldCheck,
} from 'lucide-react'
import { list } from './api'
import { Confirm } from './Overview'
import {
  stackList,
  managementKey as key,
  bindingId,
  sharedNetworks,
  checkRule,
  previewRoute,
  isStream,
  derive,
  salt,
  seal,
  unseal,
} from './management'
import './management.css'
import { Projects } from './Projects'
import { projectsOf, scopeOf, refOf, projectLink, references } from './projects'

const tabs = {
  projects: ['Progetti', GitBranch],
  secrets: ['Secrets', KeyRound],
}
import { initial, proxyInventory } from './demoConfig'
function Field({ label, value, set, options, ...props }) {
  const attrs = {
    className: 'avel-input',
    value: value ?? '',
    onChange: (e) => set(e.target.value),
    ...props,
  }
  return (
    <label>
      {label}
      {options ? (
        <Picker
          {...props}
          aria-label={label}
          value={value ?? ''}
          onValueChange={set}
          options={options}
        />
      ) : (
        <input {...attrs} />
      )}
    </label>
  )
}
function Toggle({ value, set, children }) {
  return (
    <label className="mg-toggle">
      <input
        type="checkbox"
        checked={!!value}
        onChange={(e) => set(e.target.checked)}
      />
      {children}
    </label>
  )
}
function Title({ title, children }) {
  return (
    <div className="mg-title">
      <h2>{title}</h2>
      {children}
    </div>
  )
}
function Buttons({ cancel, children }) {
  return (
    <div className="mg-buttons">
      <Button type="button" variant="secondary" onClick={cancel}>
        Annulla
      </Button>
      <Button type="submit">{children}</Button>
    </div>
  )
}
function Secrets({ data, save, stacks, services, projects, project, session }) {
  const vault = data.vault
  const [secretKey, unlock] = session
  const items = (vault?.items || []).filter(
    (i) => !project || i.scope === scopeOf(project),
  )
  const missing = project
    ? references(project, vault).filter((r) => !r.item)
    : []
  const using = (i) =>
    projects.filter((p) =>
      references(p, vault).some((r) => r.item?.id === i.id),
    )
  const owner = (i) => projects.find((p) => scopeOf(p) === i.scope)
  const [edit, set] = useState(null),
    [error, fail] = useState(''),
    [busy, wait] = useState(false),
    [remove, ask] = useState(null)
  const scopes = [
    ...projects.map((p) => [scopeOf(p), 'Progetto / ' + p.name]),
    ...stacks.map((s) => [s.id, s.label]),
    ...services.map((s) => ['service/' + s.id, 'Servizio / ' + s.name]),
  ]
  async function submit(e) {
    e.preventDefault()
    const form = e.currentTarget,
      fields = new FormData(form),
      value = fields.get('value')
    wait(true)
    fail('')
    try {
      if (!secretKey) {
        if (!vault && value !== fields.get('repeat'))
          throw Error('Le passphrase non coincidono.')
        const seed = vault?.salt || salt(),
          k = await derive(value, seed)
        if (vault) {
          try {
            await unseal(k, vault.check, 'check')
            for (const item of vault.items)
              await unseal(
                k,
                item,
                [item.id, item.name, item.scope, item.version].join(':'),
              )
          } catch {
            throw Error('Passphrase errata o archivio danneggiato.')
          }
        } else
          save({
            vault: {
              salt: seed,
              check: await seal(k, 'pilot', 'check'),
              items: [],
            },
          })
        form.reset()
        unlock(k)
      } else {
        const { name, scope } = edit
        if (
          vault.items.some(
            (x) => x.id !== edit.id && x.name === name && x.scope === scope,
          )
        )
          throw Error('Nome già presente per questa destinazione.')
        const id = edit.id || crypto.randomUUID(),
          version = (edit.version || 0) + 1
        const item = {
          id,
          scope,
          name,
          version,
          date: new Date().toISOString(),
          ...(await seal(
            secretKey,
            value,
            [id, name, scope, version].join(':'),
          )),
        }
        save({
          projects,
          vault: {
            ...vault,
            items: [item, ...vault.items.filter((i) => i.id !== id)],
          },
        })
        form.reset()
        set(null)
      }
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  if (!crypto.subtle)
    return (
      <Alert tone="warning">
        Apri Pilot su localhost o HTTPS per usare la cifratura.
      </Alert>
    )
  if (!secretKey)
    return (
      <form className="mg-form" onSubmit={submit}>
        <Title title={vault ? 'Sblocca archivio' : 'Crea archivio locale'}>
          <Lock />
        </Title>
        <p>
          Demo locale · Usa solo valori di prova. I valori sono cifrati con
          AES-GCM. Nomi e associazioni restano visibili. Senza passphrase i
          valori non sono recuperabili.
        </p>
        <div className="mg-fields">
          <label>
            Passphrase
            <input
              className="avel-input"
              name="value"
              type="password"
              autoComplete="off"
              required
              minLength={12}
              placeholder="Almeno 12 caratteri"
            />
          </label>
          {!vault && (
            <label>
              Ripeti passphrase
              <input
                className="avel-input"
                name="repeat"
                type="password"
                required
                autoComplete="off"
              />
            </label>
          )}
        </div>
        {error && <Alert tone="danger">{error}</Alert>}
        <Button type="submit" disabled={busy}>
          {vault ? 'Sblocca' : 'Crea archivio'}
        </Button>
      </form>
    )
  return (
    <>
      <Title title="Secrets">
        <div className="mg-line">
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => {
              unlock(null)
              set(null)
              fail('')
            }}
          >
            <Lock />
            Blocca
          </Button>
          <Button
            disabled={!!edit}
            onClick={() =>
              set({
                scope: scopeOf(project || projects[0]),
                name: missing[0]?.name || '',
              })
            }
          >
            <Plus />
            Nuovo secret
          </Button>
        </div>
      </Title>
      {missing.length > 0 && !edit && (
        <div className="mg-line">
          {missing.map((r) => (
            <Button
              variant="secondary"
              key={r.name}
              onClick={() => set({ name: r.name, scope: scopeOf(project) })}
            >
              <Plus />
              {r.name}
            </Button>
          ))}
        </div>
      )}
      {edit && (
        <form className="mg-form" onSubmit={submit}>
          <div className="mg-fields">
            <Field
              label="Nome"
              value={edit.name}
              disabled={!!edit.id}
              required
              pattern="[A-Z_][A-Z0-9_]*"
              placeholder="VPN_TOKEN"
              set={(name) => set({ ...edit, name: name.toUpperCase() })}
            />
            <Field
              label="Destinazione"
              value={edit.scope}
              disabled={!!edit.id || !!project}
              set={(scope) => set({ ...edit, scope })}
              options={scopes}
            />
            <label>
              Nuovo valore
              <input
                className="avel-input"
                type="password"
                required
                maxLength={4096}
                autoComplete="off"
                name="value"
              />
            </label>
          </div>
          {error && <Alert tone="danger">{error}</Alert>}
          <div className="mg-buttons">
            <Button
              type="button"
              variant="secondary"
              disabled={busy}
              onClick={() => {
                set(null)
                fail('')
              }}
            >
              Annulla
            </Button>
            <Button type="submit" disabled={busy}>
              {edit.id ? 'Conferma rotazione' : 'Salva secret'}
            </Button>
          </div>
        </form>
      )}
      {!items.length && !edit && !missing.length && (
        <p>
          Nessun secret salvato. Puoi associarlo a un progetto, stack o
          servizio.
        </p>
      )}
      {items.map((i) => (
        <article key={i.id} className="mg-item">
          <Title title={i.name}>
            <Badge tone="success">v{i.version}</Badge>
          </Title>
          <p>
            {scopes.find(([id]) => id === i.scope)?.[1]} ·{' '}
            {new Date(i.date).toLocaleString('it')}
          </p>
          <code>
            {owner(i)
              ? refOf(owner(i), i.name)
              : 'secret://' + i.scope + '/' + i.name}
          </code>
          {!project &&
            !owner(i) &&
            using(i).map((p) => (
              <a
                key={p.id}
                href={projectLink(p, 'secrets')}
                className="host-link"
              >
                Usato da {p.name}
                <ArrowRight />
              </a>
            ))}
          {owner(i) && !project && (
            <a className="host-link" href={projectLink(owner(i), 'secrets')}>
              Apri {owner(i).name} <ArrowRight />
            </a>
          )}
          {owner(i) && !Object.hasOwn(owner(i).required, i.name) && (
            <p>Non richiesto dal manifest corrente.</p>
          )}
          <div className="mg-buttons">
            <Button
              variant="secondary"
              disabled={!!edit}
              onClick={() => ask(i)}
            >
              Elimina
            </Button>
            <Button disabled={!!edit} onClick={() => set(i)}>
              Ruota
            </Button>
          </div>
        </article>
      ))}
      {remove && (
        <Confirm
          title={'Eliminare ' + remove.name + '?'}
          description={
            using(remove).length
              ? 'Il prossimo deploy sarà bloccato per ' +
                using(remove)
                  .map((p) => p.name)
                  .join(', ') +
                '. Il valore verrà perso.'
              : 'Il valore locale verrà perso.'
          }
          action="Elimina secret"
          close={() => ask(null)}
          run={() =>
            save({
              projects: projects.map((p) => ({
                ...p,
                links: Object.fromEntries(
                  Object.entries(p.links || {}).filter(
                    ([, id]) => id !== remove.id,
                  ),
                ),
              })),
              vault: {
                ...vault,
                items: vault.items.filter((i) => i.id !== remove.id),
              },
            })
          }
        />
      )}
    </>
  )
}
function Networks({ hosts, data, save }) {
  const [draft, set] = useState(data.bindings),
    [plan, review] = useState(null)
  return hosts.flatMap(sharedNetworks).map(({ host, owner, ref, members }) => {
    if (!owner)
      return (
        <Alert key={ref} tone="warning">
          Proprietario non identificato · {ref}
        </Alert>
      )
    const link = (c) => '#/docker/container/' + host.id + '/' + c.id
    const active = owner.state === 'running'
    return (
      <article className="mg-item" key={owner.id}>
        <Title title={host.name + ' / ' + owner.id}>
          <Badge tone={active ? 'success' : 'danger'}>
            {active ? 'Container attivo' : 'Rete indisponibile'}
          </Badge>
        </Title>
        <p>
          Le porte sono pubblicate da{' '}
          <a className="host-link" href={link(owner)}>
            {owner.id}
          </a>
          . Associa ogni porta all’applicazione che risponde nella rete
          condivisa.
        </p>
        {owner.ports.map((p) => {
          const id = bindingId(host, owner, p)
          return (
            <div key={id} className="mg-port">
              <code>
                {p.ip}:{p.public_port} / {p.type}
              </code>
              <ArrowRight />
              <code>
                {owner.id}:{p.private_port}
              </code>
              <Field
                label="Applicazione"
                value={draft[id] ?? p.app}
                set={(app) => set({ ...draft, [id]: app })}
                options={[
                  ['', 'Da verificare'],
                  ...members.map((c) => [c.id, c.id]),
                ]}
              />
            </div>
          )
        })}
        <h3>Dipendenze · {members.length}</h3>
        {members.map((c) => (
          <div className="mg-line" key={c.id}>
            <a className="host-link" href={link(c)}>
              {c.id}
            </a>
            <code>{c.network_mode}</code>
            <span>Stack {c.labels['com.docker.compose.project']}</span>
            <Badge tone={c.state === 'running' ? 'success' : 'warning'}>
              {c.state === 'running' ? 'Attivo' : 'Fermo'}
            </Badge>
          </div>
        ))}
        <div className="mg-buttons">
          <Button variant="secondary" onClick={() => review(owner)}>
            Piano di riavvio
          </Button>
          <Button
            disabled={JSON.stringify(draft) === JSON.stringify(data.bindings)}
            onClick={() => save({ bindings: draft })}
          >
            Salva associazioni
          </Button>
        </div>
        {plan === owner && (
          <Confirm
            title={'Riavvio coordinato · ' + owner.id}
            description="Simulazione locale del piano di intervento."
            action="Simula verifica"
            close={() => review(null)}
            run={() => {
              if (!active)
                throw Error(
                  'Proprietario non attivo. I dipendenti restano isolati.',
                )
              save({ checked: new Date().toISOString() })
            }}
          >
            <ol>
              <li>Sospendere {members.map((c) => c.id).join(', ')}.</li>
              <li>Ricreare {owner.id} e controllare il tunnel VPN.</li>
              <li>
                Se la VPN è disponibile, ricollegare i dipendenti e verificare
                le porte. Altrimenti lasciarli isolati.
              </li>
            </ol>
          </Confirm>
        )}
        {data.checked && (
          <p>
            Ultima simulazione del piano ·{' '}
            {new Date(data.checked).toLocaleString('it')}
          </p>
        )}
      </article>
    )
  })
}
const describe = (r) =>
  isStream(r)
    ? r.kind + ' ' + r.ip + ':' + r.port + ' → ' + r.target + ':' + r.toPort
    : r.domain + r.path + ' → ' + r.target
function Proxy({ data, save, hosts, draft }) {
  const [edit, set] = useState(draft || null),
    [plan, review] = useState(null),
    [error, fail] = useState(''),
    [query, search] = useState('')
  const [url, simulate] = useState('https://studio.avel.space/mcp')
  const { interfaces, listeners } = proxyInventory(hosts)
  const field = (k, label, props = {}) => (
    <Field
      label={label}
      required
      value={edit[k]}
      set={(v) => {
        fail('')
        set({ ...edit, [k]: v })
      }}
      {...props}
    />
  )
  function propose(e) {
    e.preventDefault()
    const {
      name,
      kind,
      id,
      target,
      host,
      ip,
      port,
      toPort,
      domain,
      path,
      status,
      query,
      headers,
      ws,
      rewrite,
    } = edit
    const rule = {
      name: name.trim(),
      kind,
      id,
      target: target.trim(),
      ...(isStream(edit)
        ? { host, ip, port, toPort }
        : {
            domain: domain.trim().toLowerCase(),
            path,
            ...(kind === 'Redirect'
              ? { status, query }
              : { headers, ws, rewrite }),
          }),
    }
    const issue = checkRule(rule, data.rules, listeners, interfaces)
    if (issue) return fail(issue)
    review({ rule, old: data.rules.find((x) => x.id === id) })
  }
  function apply() {
    const { rule, remove } = plan
    const rest = data.rules.filter((r) => r.id !== rule.id)
    if (!remove) {
      const issue = checkRule(rule, rest, listeners, interfaces)
      if (issue) throw Error(issue)
    }
    save({ rules: remove ? rest : [rule, ...rest] })
    set(null)
    fail('')
    search('')
  }
  const filtered = data.rules.filter((r) =>
    (r.name + ' ' + describe(r)).toLowerCase().includes(query.toLowerCase()),
  )
  return (
    <>
      <Title title="Regole di ingresso">
        <Button
          disabled={!!edit}
          onClick={() =>
            set({
              id: crypto.randomUUID(),
              kind: 'Proxy',
              path: '/',
              ip: interfaces[0].ip,
              host: interfaces[0].host,
              status: '302',
              query: true,
            })
          }
        >
          <Plus />
          Nuova regola
        </Button>
      </Title>
      {edit ? (
        <form className="mg-form" onSubmit={propose}>
          <div className="mg-fields">
            {field('name', 'Servizio', { placeholder: 'Gitea' })}
            {field('kind', 'Tipo', {
              options: ['Proxy', 'Redirect', 'TCP', 'UDP'].map((x) => [x, x]),
              set: (kind) => {
                fail('')
                set({
                  ...edit,
                  kind,
                  target: '',
                  status: edit.status || '302',
                  path: edit.path || '/',
                  ip: edit.ip || interfaces[0].ip,
                  host: edit.host || interfaces[0].host,
                })
              },
            })}
            {isStream(edit) ? (
              <>
                <Field
                  label="Interfaccia di ascolto"
                  options={interfaces.map((i) => [i.ip, i.name + ' · ' + i.ip])}
                  value={edit.ip}
                  set={(ip) => {
                    fail('')
                    set({
                      ...edit,
                      ip,
                      host: interfaces.find((i) => i.ip === ip).host,
                    })
                  }}
                />
                {field('port', 'Porta di ascolto', {
                  type: 'number',
                  min: 1,
                  max: 65535,
                })}
                {field('target', 'Host di destinazione', {
                  placeholder: '10.0.5.102',
                })}
                {field('toPort', 'Porta di destinazione', {
                  type: 'number',
                  min: 1,
                  max: 65535,
                })}
              </>
            ) : (
              <>
                {field('domain', 'Dominio')}
                {field('path', 'Percorso')}
                {field(
                  'target',
                  edit.kind === 'Proxy' ? 'Upstream' : 'URL di destinazione',
                  { type: 'url' },
                )}
                {edit.kind === 'Redirect' ? (
                  <>
                    {field('status', 'Codice HTTP', {
                      options: ['301', '302', '307', '308'].map((x) => [x, x]),
                    })}
                    <Toggle
                      value={edit.query}
                      set={(query) => set({ ...edit, query })}
                    >
                      Mantieni query string
                    </Toggle>
                  </>
                ) : (
                  <>
                    {field('rewrite', 'Riscrivi percorso', {
                      required: false,
                      placeholder: '/api',
                      pattern: '/.*',
                    })}
                    <Toggle value={edit.ws} set={(ws) => set({ ...edit, ws })}>
                      WebSocket
                    </Toggle>
                    <label>
                      Header personalizzati
                      <textarea
                        className="avel-input"
                        placeholder="X-Forwarded-Proto: https"
                        value={edit.headers || ''}
                        onChange={(e) =>
                          set({ ...edit, headers: e.target.value })
                        }
                      />
                    </label>
                  </>
                )}
              </>
            )}
          </div>
          {isStream(edit) && (
            <p>
              SSH amministrativo ·{' '}
              {
                listeners.find(
                  (l) =>
                    l.host === edit.host && l.name === 'SSH amministrativo',
                ).ip
              }
              :22 · TCP. Il controllo include le pubblicazioni Docker e gli
              ascolti su tutte le interfacce.
            </p>
          )}
          {error && <Alert tone="danger">{error}</Alert>}
          <Buttons
            cancel={() => {
              set(null)
              fail('')
            }}
          >
            Verifica regola
          </Buttons>
        </form>
      ) : (
        <input
          className="avel-input"
          type="search"
          aria-label="Cerca regole"
          placeholder="Cerca servizio, dominio o indirizzo"
          value={query}
          onChange={(e) => search(e.target.value)}
        />
      )}
      {!edit && (
        <details className="mg-test">
          <summary>Prova un percorso HTTP</summary>
          <Field label="URL di prova" value={url} set={simulate} />
          <p>Anteprima locale · Nessuna richiesta di rete</p>
          <output>{previewRoute(data.rules, url)}</output>
        </details>
      )}
      {!filtered.length && <p>Nessun risultato.</p>}
      {filtered.map((r) => (
        <article className="mg-item" key={r.id}>
          <Title title={r.name}>
            <Badge tone={r.external ? 'neutral' : 'info'}>
              {r.kind} {r.status} {r.external ? '· Esterna' : ''}
            </Badge>
          </Title>
          <code>{describe(r)}</code>
          <p>
            {isStream(r)
              ? interfaces.find((i) => i.ip === r.ip)?.name
              : r.kind === 'Redirect'
                ? r.query
                  ? 'Mantieni query string'
                  : 'Ignora query string'
                : [
                    r.ws && 'WebSocket',
                    r.rewrite && 'Riscrittura ' + r.rewrite,
                    r.headers,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
          </p>
          {r.external ? (
            <p>
              Configurazione esterna in sola lettura. Le direttive esistenti
              vengono conservate.
            </p>
          ) : (
            <div className="mg-buttons">
              <Button
                variant="ghost"
                disabled={!!edit}
                onClick={() => review({ rule: r, remove: true })}
              >
                Elimina
              </Button>
              <Button
                variant="secondary"
                disabled={!!edit}
                onClick={() => set(r)}
              >
                Modifica
              </Button>
            </div>
          )}
        </article>
      ))}
      {plan && (
        <Confirm
          title={plan.remove ? 'Eliminare la regola?' : 'Conferma regola'}
          description="Solo configurazione locale. Nessuna modifica al proxy o all’SSH dell’host."
          action={plan.remove ? 'Elimina regola' : 'Applica regola'}
          close={() => review(null)}
          run={apply}
        >
          {plan.old && <p>Prima · {describe(plan.old)}</p>}
          <p>{describe(plan.rule)}</p>
          {!plan.remove && (
            <p className="mg-line">
              <ShieldCheck />
              Nessun conflitto rilevato nella demo.
            </p>
          )}
        </Confirm>
      )}
    </>
  )
}

function Configuration({ page: Page, inventory }) {
  const [data, set] = useState(
      () => JSON.parse(localStorage.getItem(key)) || initial,
    ),
    [error, fail] = useState('')
  function save(patch) {
    const previous = JSON.parse(localStorage.getItem(key)) || initial
    if (JSON.stringify(previous) !== JSON.stringify(data)) {
      fail(
        'Configurazione cambiata in un’altra scheda. Ricarica prima di salvare.',
      )
      throw Error('Configurazione locale cambiata.')
    }
    const next = { ...data, ...patch }
    try {
      localStorage.setItem(key, JSON.stringify(next))
      set(next)
      fail('')
    } catch (e) {
      fail('Salvataggio locale non riuscito.')
      throw e
    }
  }
  return (
    <div className="management config-panel">
      {error && <Alert tone="danger">{error}</Alert>}
      <section className="panel p-card">
        <Page data={data} save={save} {...inventory} />
      </section>
    </div>
  )
}

export function SharedNetworks({ hosts }) {
  return <Configuration page={Networks} inventory={{ hosts }} />
}
export function ProxyRules({ hosts, draft }) {
  return <Configuration page={Proxy} inventory={{ hosts, draft }} />
}

function Workspace(props) {
  const projects = projectsOf(props.data, props.stacks, props.services)
  const ctx = { ...props, projects, Secrets }
  if (props.active === 'secrets')
    return (
      <>
        <div className="project-scopes">
          {projects.map((p) => {
            const refs = references(p, props.data.vault)
            return (
              <a
                key={p.id}
                className="host-link"
                href={projectLink(p, 'secrets')}
              >
                <KeyRound />
                {p.name} · {refs.filter((r) => r.item).length}/{refs.length}{' '}
                richiesti <ArrowRight />
              </a>
            )
          })}
        </div>
        <Secrets {...ctx} />
      </>
    )
  return <Projects {...ctx} />
}
export function Deployment({ tab, projectId, section }) {
  const session = useState(null)
  const active = tab === 'secrets' ? 'secrets' : 'projects'
  const [inventory, load] = useState(null),
    [error, fail] = useState('')
  useEffect(() => {
    Promise.all([list('docker'), list('services')])
      .then(([hosts, services]) =>
        load({ hosts, services, stacks: stackList(hosts) }),
      )
      .catch((e) => fail(e.message))
  }, [])
  return (
    <div className="management">
      <div className="heading">
        <div>
          <h1>Deployment</h1>
          <p>
            Gitea Actions prepara le immagini. Pilot coordina release, risorse e
            secret. Simulazione locale, senza connessioni a Gitea o agli agent.
          </p>
        </div>
      </div>
      <div className="p-tabs">
        {Object.entries(tabs).map(([id, [label, Icon]]) => (
          <button
            key={id}
            aria-pressed={active === id}
            onClick={() => (location.hash = '/deployment/' + id)}
          >
            <Icon />
            {label}
          </button>
        ))}
      </div>
      {error ? (
        <Alert tone="danger">{error}</Alert>
      ) : inventory ? (
        <Configuration
          page={Workspace}
          inventory={{ ...inventory, active, projectId, section, session }}
        />
      ) : (
        <p>Caricamento…</p>
      )}
    </div>
  )
}
