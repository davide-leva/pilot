import React, { useEffect, useState } from 'react'
import { Alert, Badge, Button } from '@avel/ui'
import {
  ArrowRight,
  CheckCircle2,
  FileCode2,
  GitBranch,
  GitCommitHorizontal,
  KeyRound,
  RefreshCw,
  Server,
  ShieldCheck,
  TriangleAlert,
} from 'lucide-react'
import {
  projectList,
  createProject,
  editProject,
  verifyInjection,
  deployProject,
  secretList,
  list,
  lab,
} from './api'
import { ManifestTabs, ProjectNav, ProjectIndex, sections } from './Projects'
import { projectLink } from './projects'
import { asProject, projectInput, injectionPlan } from './projectServer'
import { SecretEditor, ServerSecrets } from './ServerSecrets'
import { Picker } from './Picker'
import { Confirm } from './Overview'
import './management.css'
import './projects.css'

const short = (sha) => sha?.slice(0, 8) || '—'
const date = (value) =>
  new Date(value).toLocaleString('it-IT', {
    dateStyle: 'short',
    timeStyle: 'short',
  })
const status = (b) =>
  !b
    ? 'In attesa'
    : b.status === 'failed'
      ? 'Build non riuscita'
      : b.status === 'blocked'
        ? 'Verifica bloccata'
        : !b.current_policy
          ? 'Permessi cambiati'
          : 'Riuscita'
function badge(p) {
  const label = !p.builds.length
    ? 'In attesa di build'
    : !p.builds[0].compose
      ? status(p.builds[0])
      : p.missing.length
        ? 'Secret mancanti'
        : !injectionPlan(p, p.builds[0]) || p.blockers.length
          ? 'Deploy sospeso'
          : 'Release verificata'
  return (
    <Badge
      tone={
        label === 'Release verificata'
          ? 'success'
          : p.builds.length
            ? 'warning'
            : 'neutral'
      }
    >
      {label}
    </Badge>
  )
}

export function ServerDeployment({ tab, ...route }) {
  const secrets = tab === 'secrets'
  return (
    <main className="wrap">
      <div className="management">
        <div className="heading">
          <div>
            <h1>Deployment</h1>
            <p>
              Gitea Actions prepara le immagini. Pilot verifica release, risorse
              e secret.
            </p>
          </div>
        </div>
        <div className="p-tabs">
          {[
            ['projects', 'Progetti', GitBranch],
            ['secrets', 'Secrets', KeyRound],
          ].map(([key, title, Icon]) => (
            <button
              key={key}
              aria-pressed={key === (secrets ? 'secrets' : 'projects')}
              onClick={() => (location.hash = '/deployment/' + key)}
            >
              <Icon />
              {title}
            </button>
          ))}
        </div>
        {secrets ? <ServerSecrets embedded /> : <ServerProjects {...route} />}
      </div>
    </main>
  )
}

function ServerProjects({ projectId, section }) {
  const [rows, set] = useState(null),
    [error, fail] = useState(''),
    [busy, wait] = useState(false),
    [adding, add] = useState(false)
  async function reload() {
    wait(true)
    fail('')
    try {
      set((await projectList()).map(asProject))
    } catch (e) {
      fail(e.message)
      set(null)
    } finally {
      wait(false)
    }
  }
  useEffect(() => {
    reload()
  }, [])
  const p = rows?.find((x) => x.id === projectId)
  return (
    <div className="management config-panel">
      <section className="panel p-card">
        <div className="project-refresh">
          <Button
            size="sm"
            variant="ghost"
            aria-label="Aggiorna progetti"
            disabled={busy}
            onClick={reload}
          >
            <RefreshCw />
          </Button>
        </div>
        {error && <Alert tone="danger">{error}</Alert>}
        {busy && !rows && <p>Caricamento…</p>}
        {rows &&
          (p && !adding ? (
            <>
              <div className="actions">
                {rows
                  .filter((x) => x.repo_id === p.repo_id && x.repo === p.repo)
                  .map((x) => (
                    <a
                      key={x.id}
                      className="host-link"
                      aria-current={x.id === p.id ? 'page' : undefined}
                      href={projectLink(x, section)}
                    >
                      {x.policy.environment || x.id} · {x.policy.Host}
                    </a>
                  ))}
                {p.repo.startsWith('https://') && (
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => add(true)}
                  >
                    Aggiungi destinazione
                  </Button>
                )}
              </div>
              <Detail key={p.id} p={p} section={section} reload={reload} />
            </>
          ) : adding ? (
            <Add
              base={p}
              cancel={() => add(false)}
              created={async (id) => {
                add(false)
                await reload()
                location.hash = projectLink({ id }, 'settings')
              }}
            />
          ) : (
            <>
              {projectId && (
                <Alert tone="warning">Progetto non disponibile.</Alert>
              )}
              <ProjectIndex
                projects={rows}
                add={() => add(true)}
                getPlan={(p) => p}
                badge={badge}
              />
              {!rows.length && (
                <p>Collega il primo repository Gitea per iniziare.</p>
              )}
            </>
          ))}
      </section>
    </div>
  )
}

function Add({ created, cancel, base }) {
  const defaults = base
    ? {
        repo: base.repo,
        repo_id: base.repo_id,
        branch: base.branch,
        workflow: base.policy.Workflow,
        stack: base.stack,
        service: base.policy.Service,
        image: base.policy.Image,
        variables: base.refs.join(', '),
        port: base.policy.Port || '',
        publish: base.policy.Publish || '',
      }
    : {}
  const [hosts, setHosts] = useState([]),
    [error, fail] = useState(''),
    [busy, wait] = useState(false)
  useEffect(() => {
    list('docker')
      .then(setHosts)
      .catch((e) => fail(e.message))
  }, [])
  async function submit(e) {
    e.preventDefault()
    if (!e.currentTarget.checkValidity())
      return fail('Completa i campi obbligatori e verifica gli indirizzi.')
    wait(true)
    try {
      const input = projectInput(
        Object.fromEntries(new FormData(e.currentTarget)),
      )
      await createProject(input)
      await created(input.name)
    } catch (e) {
      fail(e instanceof TypeError ? 'Verifica gli URL inseriti.' : e.message)
      wait(false)
    }
  }
  return (
    <form className="mg-form" noValidate onSubmit={submit}>
      <h2>Nuovo progetto</h2>
      <p>
        Collega un repository Gitea e definisci la destinazione autorizzata.
        Ogni destinazione ha un nome di progetto univoco, permessi, credenziali,
        webhook e storico indipendenti. Se specifichi un ambiente, Pilot legge i
        file da .pilot/targets/ambiente/. Potrai aggiungere le credenziali dalla
        scheda Secrets.
      </p>
      <div className="mg-fields">
        {[
          ['name', 'Nome progetto', 'studio'],
          [
            'repo',
            'Repository Gitea',
            'https://git.example.org/team/studio.git',
          ],
          ['environment', 'Ambiente di deploy', 'staging'],
          ['repo_id', 'ID repository Gitea', '13'],
          ['branch', 'Ramo', 'main', 'main'],
          ['workflow', 'Workflow', 'build', 'build'],
          ['stack', 'Stack', 'studio'],
          ['service', 'Servizio Compose', 'studio'],
          ['image', 'Immagine senza tag', 'registry.example.org/team/studio'],
          [
            'health',
            'URL di verifica facoltativo',
            'https://studio.example.org/api/health',
          ],
          ['port', 'Porta interna del servizio', '8080'],
          ['publish', 'Porta pubblicata sull’host', '18080'],
          [
            'variables',
            'Secret richiesti · solo nomi',
            'DATABASE_URL, API_KEY',
          ],
        ].map(([name, label, placeholder, initial]) => (
          <label key={name}>
            {label}
            <input
              className="avel-input"
              required={
                name === 'environment'
                  ? !!base
                  : !['health', 'port', 'publish', 'variables'].includes(name)
              }
              name={name}
              readOnly={!!base && ['repo', 'repo_id'].includes(name)}
              defaultValue={defaults[name] ?? initial}
              placeholder={placeholder}
              autoComplete="off"
            />
          </label>
        ))}
        <label>
          Host autorizzato
          {hosts.length ? (
            <Picker name="host" options={hosts.map((h) => [h.name, h.name])} />
          ) : (
            <input
              className="avel-input"
              required
              name="host"
              placeholder="harbor"
            />
          )}
        </label>
      </div>
      <label className="mg-toggle">
        <input type="checkbox" name="private_registry" />
        Registro privato con token Bearer
      </label>
      <label className="mg-toggle">
        <input type="checkbox" name="rollback" />
        Consenti il ripristino in caso di verifica HTTP fallita
      </label>
      {error && <Alert tone="danger">{error}</Alert>}
      <div className="mg-buttons">
        <Button
          type="button"
          disabled={busy}
          variant="secondary"
          onClick={cancel}
        >
          Annulla
        </Button>
        <Button disabled={busy} type="submit">
          Collega progetto
        </Button>
      </div>
    </form>
  )
}

const deployStates = {
  queued: 'In coda',
  running: 'In corso',
  healthy: 'Verificato',
  rolled_back: 'Ripristinato',
  manual: 'Intervento richiesto',
  blocked: 'Bloccato',
  superseded: 'Superato',
}
function Detail({ p, section, reload }) {
  const history = p.deployments || []
  const latest = history[0]
  const healthy = history.find((d) => d.state === 'healthy')
  const active = history.some((d) => ['queued', 'running'].includes(d.state))
  useEffect(() => {
    if (!active) return
    const id = setTimeout(reload, 4000)
    return () => clearTimeout(id)
  }, [active, p])

  const tab = Object.hasOwn(sections, section) ? section : 'overview'
  const [selected, select] = useState(''),
    [error, fail] = useState(''),
    [busy, wait] = useState(false),
    [verified, mark] = useState('')
  const b =
    p.builds.find((x) => x.key === selected) ||
    p.builds.find((x) => x.compose) ||
    p.builds[0]
  const [review, showReview] = useState(null)
  const plan = injectionPlan(p, b)
  async function prepare() {
    wait(true)
    fail('')
    try {
      showReview(await deployProject(p.id, { release: plan }))
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  const policy = p.policy
  const signature = JSON.stringify(plan)
  async function save(fields) {
    wait(true)
    fail('')
    mark('')
    try {
      await editProject(p.id, { revision: p.settings.revision, ...fields })
      await reload()
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  async function verify() {
    wait(true)
    fail('')
    mark('')
    try {
      const result = await verifyInjection(p.id, plan)
      if (result?.verified) mark(signature)
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  const injection = (
    <>
      {!!p.refs.length && (
        <>
          <Button variant="secondary" disabled={!plan || busy} onClick={verify}>
            <KeyRound />
            Verifica iniezione
          </Button>
          {verified === signature && plan ? (
            <Alert tone="success">
              Pilot ha verificato{' '}
              {p.refs.length === 1
                ? 'una variabile'
                : p.refs.length + ' variabili'}{' '}
              per la release #{b.number}. Nessun container è stato modificato.
            </Alert>
          ) : (
            <p>
              La verifica prepara le variabili in memoria. Saranno applicate al
              container durante il deploy.
            </p>
          )}
          {!plan && (
            <p>
              {!b?.compose ? (
                'Seleziona una release verificata.'
              ) : p.missing.length ? (
                tab === 'secrets' ? (
                  'Crea o collega i secret mancanti.'
                ) : (
                  <a className="host-link" href={projectLink(p, 'secrets')}>
                    Completa i riferimenti <ArrowRight />
                  </a>
                )
              ) : (
                <a className="host-link" href={projectLink(p, 'settings')}>
                  Verifica le autorizzazioni della destinazione
                </a>
              )}
            </p>
          )}
        </>
      )}
    </>
  )
  return (
    <div className="project-detail">
      <ProjectNav
        p={p}
        badge={badge(p)}
        host={policy.Host}
        tab={tab}
        missing={p.missing.length}
      />
      {error && <Alert tone="danger">{error}</Alert>}
      {tab === 'overview' && (
        <>
          {latest && (
            <p>
              <a className="host-link" href={projectLink(p, 'history')}>
                Deploy #{latest.run_id} · {deployStates[latest.state]}
              </a>{' '}
              {latest.message}
            </p>
          )}
          <div className="release-grid">
            <div>
              <small>
                <GitCommitHorizontal />
                Gitea Actions
              </small>
              <strong>
                {p.builds[0] ? 'Build #' + p.builds[0].number : 'In attesa'}
              </strong>
              <span>
                {short(p.builds[0]?.sha)} · {status(p.builds[0])}
              </span>
            </div>
            <div>
              <small>
                <Server />
                Ultima release sana
              </small>
              <strong>
                {healthy ? 'Build #' + healthy.run_id : 'Nessuna'}
              </strong>
              <span>
                {healthy
                  ? short(healthy.sha) + ' · ' + date(healthy.finished_at)
                  : 'In attesa di una verifica riuscita'}
              </span>
            </div>
            <a href={projectLink(p, 'secrets')}>
              <small>
                <KeyRound />
                Secrets
              </small>
              <strong>
                {p.refs.length - p.missing.length} di {p.refs.length}
              </strong>
              <span>
                {p.missing.length
                  ? 'Completa i riferimenti'
                  : 'Vedi associazioni'}{' '}
                <ArrowRight />
              </span>
            </a>
          </div>
          <div className="project-columns">
            <section>
              <h3>Piano di deploy</h3>
              {b && (
                <label>
                  Release da esaminare
                  <Picker
                    aria-label="Release da esaminare"
                    value={b.key}
                    onValueChange={select}
                    options={p.builds.map((x) => [
                      x.key,
                      '#' + x.number + ' · ' + short(x.sha) + ' · ' + status(x),
                    ])}
                  />
                </label>
              )}
              <div className="deploy-plan">
                {[
                  [
                    'Workflow e commit',
                    policy.Workflow + ' · ' + short(b?.sha),
                    !!b?.compose,
                  ],
                  [
                    'Immagine',
                    b?.digest ? b.digest.slice(0, 19) + '…' : 'Digest assente',
                    !!b?.compose,
                  ],
                  [
                    'Destinazione',
                    policy.Host + ' / ' + p.stack,
                    p.inventory_known && p.settings.allowed,
                  ],
                  [
                    'Secrets',
                    p.missing.length
                      ? p.missing.join(', ')
                      : p.refs.length + ' richiesti',
                    !p.missing.length,
                  ],
                ].map(([name, value, ok]) => (
                  <div key={name} className="plan-row">
                    {ok ? <CheckCircle2 /> : <TriangleAlert />}
                    <b>{name}</b>
                    <span>{value}</span>
                  </div>
                ))}
                {p.refs
                  .filter((name) => p.versions[name])
                  .map((name) => (
                    <p key={name}>
                      {name} ·{' '}
                      {p.versions[name] ? 'v' + p.versions[name] : 'Mancante'}
                    </p>
                  ))}
                {b?.issue && <Alert tone="danger">{b.issue}</Alert>}
                {b && !b.current_policy && (
                  <p>I permessi sono cambiati. Serve una nuova build.</p>
                )}
                <details>
                  <summary>Ingressi · {policy.Domain ? 1 : 0}</summary>
                  {policy.Domain && (
                    <p>
                      {policy.Domain} → {policy.Service}:{policy.Port}
                    </p>
                  )}
                </details>
                <details>
                  <summary>Dettagli della release</summary>
                  <p>Commit · {b?.sha || '—'}</p>
                  <p>Immagine · {b?.digest || '—'}</p>
                  <p>
                    Immagine attuale ·{' '}
                    {p.observed_image ||
                      (p.inventory_known
                        ? 'Servizio da creare'
                        : 'Inventario non disponibile')}
                  </p>
                </details>
                {p.blockers
                  .filter(
                    (reason) => !reason.startsWith('Manca il secret per '),
                  )
                  .map((reason) => (
                    <p key={reason}>{reason}</p>
                  ))}
                {!p.settings.allowed && (
                  <p>Il deploy sulla destinazione è disabilitato.</p>
                )}
                {injection}
                <Button
                  disabled={busy || active || !plan || !!p.blockers.length}
                  onClick={prepare}
                >
                  Verifica e distribuisci
                </Button>
                {review && (
                  <Confirm
                    title="Conferma deploy"
                    description={`Pilot aggiornerà lo stack ${p.stack} su ${p.host.name}. Il piano resta valido per cinque minuti.`}
                    action="Distribuisci"
                    close={() => showReview(null)}
                    run={async () => {
                      await deployProject(p.id, { id: review.id })
                      await reload()
                    }}
                  >
                    <div
                      style={{
                        maxHeight: '55vh',
                        overflowY: 'auto',
                        overflowWrap: 'anywhere',
                      }}
                    >
                      <p>
                        Build #{review.plan.run_id} · {review.plan.sha}
                      </p>
                      <p>
                        Immagine attuale ·{' '}
                        {review.plan.before || 'Prima installazione'}
                      </p>
                      <p>Nuova immagine · {review.plan.target}</p>
                      {review.plan.irreversible && (
                        <Alert tone="warning">
                          Questa release dichiara una migrazione irreversibile.
                          In caso di errore dovrai intervenire manualmente.
                        </Alert>
                      )}
                      {Object.entries(review.plan.pins || {}).map(([k, v]) => (
                        <p key={k}>
                          {k} · versione {v.version}
                        </p>
                      ))}
                      {policy.Domain && (
                        <p>
                          DNS, certificato e proxy per {policy.Domain}
                          {policy.Monitor && ' con monitoraggio'}
                        </p>
                      )}
                      {review.plan.resources?.map(({ change }) => (
                        <div key={change.kind}>
                          <strong>
                            {
                              {
                                records: 'DNS',
                                certs: 'Certificato',
                                routes: 'Proxy',
                              }[change.kind]
                            }
                          </strong>{' '}
                          ·{' '}
                          {change.changes.length
                            ? change.changes
                                .map(
                                  (d) =>
                                    d.field +
                                    ' ' +
                                    d.actual +
                                    ' → ' +
                                    d.expected,
                                )
                                .join(', ')
                            : 'già configurato'}
                        </div>
                      ))}
                    </div>
                  </Confirm>
                )}
              </div>
            </section>
            <aside>
              <h3>Repository</h3>
              <p>{p.repo}</p>
              {p.sha && (
                <p>
                  Ultimo push · {short(p.sha)} · {date(p.received_at)}
                </p>
              )}
              {p.issue && <Alert tone="warning">{p.issue}</Alert>}
              <a href={projectLink(p, 'files')} className="host-link">
                <FileCode2 />
                Apri manifest <ArrowRight />
              </a>
              <h3>Webhook Gitea</h3>
              <code>
                {location.origin}/api/projects/{p.id}/gitea
              </code>
              <p>
                Il completamento dell’intero workflow autorizza la verifica
                della release.
              </p>
              <a href={projectLink(p, 'settings')} className="host-link">
                <ShieldCheck />
                Autorizzazioni
              </a>
            </aside>
          </div>
        </>
      )}
      {tab === 'files' && (
        <>
          <h3>
            {p.policy.environment
              ? '.pilot/targets/' + p.policy.environment + '/'
              : '.pilot/'}{' '}
            · {short(b?.sha)}
          </h3>
          <p>
            File ricostruiti dai permessi di Pilot.{' '}
            {b?.compose
              ? 'Il Compose della release usa il digest verificato.'
              : 'Modello per il repository. Nessuna release verificata selezionata.'}
          </p>
          <ManifestTabs
            files={{
              'pilot.yml': p.files['pilot.yml'],
              ...p.files,
              ...(b?.compose ? { 'release.yml': b.compose } : {}),
            }}
          />
        </>
      )}
      {tab === 'secrets' && (
        <ProjectSecrets p={p} reload={reload} save={save} busy={busy}>
          {injection}
        </ProjectSecrets>
      )}
      {tab === 'history' && (
        <>
          <h3>Deploy e ripristini</h3>
          {!history.length && <p>Nessun deploy registrato.</p>}
          {history.map((d) => (
            <details key={d.id}>
              <summary>
                #{d.run_id} · {deployStates[d.state]} ·{' '}
                {d.automatic ? 'Automatico' : 'Manuale'} ·{' '}
                {date(d.confirmed_at)}
              </summary>
              {d.events?.map((event, i) => (
                <p key={i}>
                  {date(event.at)} · {event.message}
                </p>
              ))}
              <p>
                {d.message}{' '}
                {d.restored && 'Release ripristinata #' + d.restored}
              </p>
              <p style={{ overflowWrap: 'anywhere' }}>
                Commit {d.sha} · tentativo {d.attempt}
                <br />
                {d.digest}
              </p>
              {d.finished_at && <p>Concluso il {date(d.finished_at)}</p>}
            </details>
          ))}
          <h3>Build Gitea</h3>
          {p.builds.map((x) => (
            <div className="project-ref" key={x.key}>
              <strong>
                #{x.number} · {status(x)}
              </strong>
              <code>{short(x.sha)}</code>
              <span>{date(x.received_at)}</span>
              <a
                className="host-link"
                onClick={() => select(x.key)}
                href={projectLink(p)}
              >
                Esamina <ArrowRight />
              </a>
              {x.issue && <p>{x.issue}</p>}
            </div>
          ))}
        </>
      )}
      {tab === 'settings' && (
        <Settings p={p} save={save} busy={busy} key={p.settings.revision} />
      )}
    </div>
  )
}

function ProjectSecrets({ p, reload, save, busy, children }) {
  const [edit, show] = useState(null),
    [items, set] = useState(null),
    [error, fail] = useState('')
  useEffect(() => {
    let active = true
    set(null)
    secretList()
      .then((rows) => {
        if (active) set(rows)
      })
      .catch((e) => {
        if (active) fail(e.message)
      })
    return () => {
      active = false
    }
  }, [p])
  function action(ref) {
    const item = items?.find((i) => i.ref === ref)
    return (
      <Button
        disabled={busy || !items}
        size="sm"
        variant="secondary"
        onClick={() =>
          show({ action: item ? 'rotate' : 'create', item, fixedRef: ref })
        }
      >
        {item ? 'Ruota' : 'Crea secret'}
      </Button>
    )
  }
  return (
    <>
      <h3>
        Riferimenti in{' '}
        {p.policy.environment
          ? '.pilot/targets/' + p.policy.environment + '/'
          : '.pilot/'}
        pilot.yml
      </h3>
      {error && <Alert tone="danger">{error}</Alert>}
      {p.refs.map((name) => {
        const pin = p.pins[name],
          ref = p.policy.Secrets[name],
          linked = pin.ref !== ref
        const options = [
          ['', 'Secret del progetto'],
          ...Object.values(p.choices).map((x) => [
            x.id,
            x.ref + ' · v' + x.version,
          ]),
        ]
        if (linked && !p.choices[pin.id])
          options.push([pin.id, 'Associazione non disponibile'])
        return (
          <div key={name} className="project-ref">
            <strong>{name}</strong>
            <code>{ref}</code>
            {options.length > 1 && (
              <Picker
                disabled={busy}
                className="secret-binding"
                aria-label={'Associazione ' + name}
                value={linked ? pin.id : ''}
                onValueChange={(secret_id) =>
                  save({ variable: name, secret_id })
                }
                options={options}
              />
            )}
            <Badge tone={pin.version ? 'success' : 'warning'}>
              {pin.version ? 'v' + pin.version : 'Mancante'}
            </Badge>
            {!linked ? (
              action(ref)
            ) : (
              <a href="#/deployment/secrets" className="host-link">
                Apri Secrets <ArrowRight />
              </a>
            )}
          </div>
        )
      })}
      {!p.refs.length && <p>Il manifest non richiede secret.</p>}
      {children}
      {!(lab && p.id === 'studio') && (
        <>
          <h3>Credenziali del connettore</h3>
          <p>
            La chiave del webhook richiede almeno 32 byte. Il token Gitea deve
            avere accesso in lettura al repository e ad Actions.
          </p>
          {['hook', 'reader', 'registry'].map((kind) => {
            const ref = 'secret://git-' + p.id + '/' + kind
            return (
              <div className="project-ref" key={kind}>
                <code>{ref}</code>
                {action(ref)}
              </div>
            )
          })}
        </>
      )}
      {edit && (
        <SecretEditor
          {...edit}
          close={() => show(null)}
          saved={() => {
            show(null)
            reload()
          }}
        />
      )}
    </>
  )
}

function Settings({ p, save, busy }) {
  const [s, set] = useState(p.settings)

  const policy = p.policy
  return (
    <form
      noValidate
      onSubmit={async (e) => {
        e.preventDefault()
        await save(s)
      }}
    >
      <h3>Autorizzazioni Pilot</h3>
      <p>
        Queste scelte sono salvate fuori dal repository. Il manifest non può
        estenderle.
      </p>
      <div className="project-ref">
        <ShieldCheck />
        <strong>
          {policy.Host} / {policy.Stack}
        </strong>
        <span>
          Compose · {policy.Service} · {policy.Domain || 'Nessun ingresso'}
        </span>
      </div>
      {[
        ['allowed', 'Consenti il deploy su questa destinazione', false],
        [
          'resources',
          policy.Domain
            ? 'Consenti certificati e proxy per ' + policy.Domain
            : 'Nessuna risorsa proxy autorizzata',
          !policy.Domain,
        ],
        [
          'automatic',
          'Deploy automatico dopo una build verificata',
          !s.allowed || (!!policy.Domain && !s.resources),
        ],
      ].map(([key, title, disabled]) => (
        <label key={key} className="mg-toggle">
          <input
            type="checkbox"
            checked={s[key]}
            disabled={busy || disabled}
            onChange={(e) => {
              set({
                ...s,
                [key]: e.target.checked,
                ...((key === 'allowed' || key === 'resources') &&
                !e.target.checked
                  ? { automatic: false }
                  : {}),
              })
            }}
          />
          {title}
        </label>
      ))}
      <p>
        Il deploy automatico si applica alle prossime build verificate. Se
        arrivano più release mentre l’host è occupato, Pilot distribuisce la più
        recente.
      </p>
      <p>
        Immagine · <code>{policy.Image}</code>
      </p>
      <p>Ripristino su errore · {policy.Rollback ? 'attivo' : 'disattivato'}</p>
      <Button
        type="submit"
        disabled={busy || JSON.stringify(s) === JSON.stringify(p.settings)}
      >
        Salva autorizzazioni
      </Button>
    </form>
  )
}
