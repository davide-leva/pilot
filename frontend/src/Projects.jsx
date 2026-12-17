import { Picker } from './Picker'
import React, { useState } from 'react'
import { Alert, Badge, Button } from '@avel/ui'
import {
  ArrowLeft,
  ArrowRight,
  Box,
  CheckCircle2,
  ChevronRight,
  FileCode2,
  GitBranch,
  GitCommitHorizontal,
  KeyRound,
  Plus,
  Server,
  ShieldCheck,
  TriangleAlert,
} from 'lucide-react'
import { Confirm } from './Overview'
import {
  buildIssue,
  deploy,
  makeProject,
  manifests,
  projectLink,
  receive,
  releasePlan,
  validProject,
  refName,
} from './projects'
import './projects.css'

const date = (value) =>
  new Date(value).toLocaleString('it', {
    dateStyle: 'short',
    timeStyle: 'short',
  })
const short = (sha) => sha?.slice(0, 8) || '—'
export const sections = {
  overview: 'Riepilogo',
  files: 'Manifest',
  secrets: 'Secrets',
  history: 'Cronologia',
  settings: 'Autorizzazioni',
}
function status(p, plan) {
  if (p.history[0]?.status === 'Intervento richiesto')
    return ['Intervento richiesto', 'danger']
  if (!p.builds.length) return ['In attesa di build', 'neutral']
  if (
    p.history[0]?.status === 'Ripristinato' &&
    p.history[0].delivery === p.builds[0].delivery
  )
    return ['Ripristinato', 'warning']
  if (plan.blockers.length)
    return [
      buildIssue(p, p.builds[0]) ||
        (plan.missing.length ? 'Secret mancanti' : 'Deploy sospeso'),
      'warning',
    ]
  if (plan.unchanged) return ['In esecuzione', 'success']
  return ['Pronto al deploy', 'info']
}
function State({ p, plan }) {
  const [label, tone] = status(p, plan)
  return <Badge tone={tone}>{label}</Badge>
}
function AddProject({ ctx, cancel }) {
  const [error, fail] = useState('')
  function submit(e) {
    e.preventDefault()
    if (!e.currentTarget.checkValidity())
      return fail('Verifica i campi obbligatori.')
    const values = Object.fromEntries(new FormData(e.target))
    const required = Object.fromEntries(
      values.variables
        .split(/[\s,]+/)
        .filter(Boolean)
        .map((n) => [n, refName(n)]),
    )
    const p = makeProject({
      ...values,
      id: values.stack,
      host: Number(values.host),
      required,
    })
    const issue = validProject(p, ctx.projects)
    if (issue) return fail(issue)
    ctx.save({ projects: [p, ...ctx.projects] })
    cancel()
    location.hash = projectLink(p)
  }
  return (
    <form noValidate className="mg-form" onSubmit={submit}>
      <h2>Nuovo progetto</h2>
      <p>
        Collega un repository Gitea. Per la demo, indica i dati che Pilot
        leggerà da <code>.pilot/pilot.yml</code> e autorizza la destinazione.
      </p>
      <div className="mg-fields">
        {[
          ['name', 'Nome progetto', 'Studio'],
          [
            'repo',
            'Repository Gitea',
            'https://gitea.example.org/team/studio.git',
          ],
          ['branch', 'Ramo', 'main', 'main'],
          ['workflow', 'Workflow', 'build', 'build'],
          ['stack', 'Stack e identificativo progetto', 'studio'],
          ['health', 'URL di verifica', 'https://studio.example.org/health'],
        ].map(([name, label, placeholder, initial]) => (
          <label key={name}>
            {label}
            <input
              required
              className="avel-input"
              name={name}
              defaultValue={initial}
              placeholder={placeholder}
              type={['repo', 'health'].includes(name) ? 'url' : 'text'}
            />
          </label>
        ))}
        <label>
          Host autorizzato
          <Picker name="host" options={ctx.hosts.map((h) => [h.id, h.name])} />
        </label>
        <label>
          Secret richiesti · solo nomi
          <input
            className="avel-input"
            name="variables"
            placeholder="DATABASE_URL, API_KEY"
            autoComplete="off"
          />
        </label>
      </div>
      {error && <Alert tone="danger">{error}</Alert>}
      <div className="mg-buttons">
        <Button type="button" variant="secondary" onClick={cancel}>
          Annulla
        </Button>
        <Button type="submit">Collega progetto</Button>
      </div>
    </form>
  )
}
export function Projects(ctx) {
  const [add, show] = useState(false)
  const p = ctx.projects.find((x) => x.id === ctx.projectId)
  if (p) return <Detail key={p.id} p={p} ctx={ctx} />
  if (add) return <AddProject ctx={ctx} cancel={() => show(false)} />
  return (
    <ProjectIndex
      projects={ctx.projects}
      add={() => show(true)}
      getPlan={(p) => releasePlan(p, p.builds[0], ctx)}
      badge={(p, plan) => <State p={p} plan={plan} />}
    />
  )
}
export function ProjectIndex({ projects, add, getPlan, badge }) {
  return (
    <div className="project-index">
      <div className="mg-title">
        <h2>Progetti · {projects.length}</h2>
        <Button onClick={add}>
          <Plus />
          Nuovo progetto
        </Button>
      </div>
      {projects.map((p) => {
        const b = p.builds[0],
          plan = getPlan(p)
        return (
          <article className="project-row" key={p.id}>
            <a className="project-name" href={projectLink(p)}>
              <span className="project-mark">
                <Box />
              </span>
              <div>
                <strong>{p.name}</strong>
                <small>{p.repo.replace(/^https:\/\//, '')}</small>
              </div>
            </a>
            <div>
              <small>
                <Server />
                Destinazione
              </small>
              {plan.host?.name} / {p.stack}
            </div>
            <div>
              <small>
                <GitBranch />
                {p.branch}
              </small>
              {b ? '#' + b.number + ' · ' + short(b.sha) : 'Nessuna build'}
            </div>
            <a href={projectLink(p, 'secrets')} className="host-link">
              <KeyRound />
              {plan.refs.length - plan.missing.length}/{plan.refs.length}{' '}
              Secrets
            </a>
            <a href={projectLink(p)} className="project-state">
              {badge(p, plan)}
              <ChevronRight />
            </a>
          </article>
        )
      })}
    </div>
  )
}
function Detail({ p, ctx }) {
  const { section, Secrets } = ctx
  const tab = Object.hasOwn(sections, section) ? section : 'overview'
  const [scenario, simulate] = useState('success'),
    [selected, select] = useState(''),
    [pending, review] = useState(null),
    [outcome, result] = useState('healthy'),
    [message, notify] = useState('')
  const b = p.builds.find((x) => x.delivery === selected) || p.builds[0]
  const plan = releasePlan(p, b, ctx)
  function store(next) {
    ctx.save({ projects: ctx.projects.map((x) => (x.id === p.id ? next : x)) })
  }
  function event() {
    let next = receive(p, scenario)
    const build = next.builds[0]
    const preview = releasePlan(next, build, ctx)
    let feedback =
      buildIssue(next, build) ||
      'Build completata. Controlla il piano prima del deploy.'
    if (next.auto && !preview.blockers.length) {
      next = deploy(next, build, ctx, 'healthy', 'auto')
      feedback = 'Deploy automatico simulato. Verifica HTTP superata.'
    } else if (preview.blockers.length) feedback = preview.blockers.join(' · ')
    store(next)
    select('')
    notify(feedback)
  }
  function request(build) {
    result('healthy')
    review(build)
  }
  const latest = releasePlan(p, p.builds[0], ctx)
  return (
    <div className="project-detail">
      <ProjectNav
        p={p}
        tab={tab}
        badge={<State p={p} plan={latest} />}
        host={plan.host?.name}
        missing={latest.missing.length}
      />
      {tab === 'overview' && (
        <>
          <div className="release-grid">
            <div>
              <small>
                <GitCommitHorizontal />
                Gitea Actions
              </small>
              <strong>{b ? 'Build #' + b.number : 'In attesa'}</strong>
              <span>
                {b
                  ? short(b.sha) + ' · ' + (buildIssue(p, b) || 'Riuscita')
                  : p.workflow + ' · ' + p.branch}
              </span>
            </div>
            <div>
              <small>
                <Server />
                Ultima release sana
              </small>
              <strong>{p.live ? short(p.live.sha) : 'Nessuna'}</strong>
              <span>
                {p.live ? date(p.live.date) : 'Primo deploy da eseguire'}
              </span>
            </div>
            <a href={projectLink(p, 'secrets')}>
              <small>
                <KeyRound />
                Secrets
              </small>
              <strong>
                {plan.refs.length - plan.missing.length} di {plan.refs.length}
              </strong>
              <span>
                {plan.missing.length
                  ? 'Completa i riferimenti'
                  : 'Vedi associazioni'}{' '}
                <ArrowRight />
              </span>
            </a>
          </div>
          <div className="project-columns">
            <section>
              <h3>Piano di deploy</h3>
              {p.builds.length > 1 && (
                <label>
                  Release da esaminare
                  <Picker
                    value={b.delivery}
                    onValueChange={(id) => {
                      select(id)
                      notify('')
                    }}
                    options={p.builds.map((x) => [
                      x.delivery,
                      '#' +
                        x.number +
                        ' · ' +
                        short(x.sha) +
                        ' · ' +
                        (buildIssue(p, x) || 'Riuscita'),
                    ])}
                  />
                </label>
              )}
              <Plan p={p} b={b} plan={plan} />
              <Button
                disabled={!!plan.blockers.length || plan.unchanged}
                onClick={() => request(b)}
              >
                {plan.unchanged
                  ? 'Release già attiva'
                  : 'Verifica e distribuisci'}
              </Button>
            </section>
            <aside>
              <h3>Repository</h3>
              <p>{p.repo}</p>
              {plan.stack && (
                <p>
                  <a
                    className="host-link"
                    href={'#/docker/stacks/' + plan.stack.id}
                  >
                    Apri stack Docker <ArrowRight />
                  </a>
                </p>
              )}
              <a className="host-link" href={projectLink(p, 'files')}>
                <FileCode2 />
                Esplora .pilot/
              </a>
              <h3>Evento di prova</h3>
              <p>
                Simula il completamento del workflow{' '}
                <strong>{p.workflow}</strong> su {p.branch}.{' '}
                {p.auto
                  ? 'Deploy automatico abilitato.'
                  : 'Approvazione manuale.'}
              </p>
              <Picker
                aria-label="Esito build"
                value={scenario}
                onValueChange={simulate}
                options={[
                  ['success', 'Build riuscita'],
                  ['failure', 'Build fallita'],
                  ['missing', 'Digest mancante'],
                  ['unsigned', 'Firma non verificata'],
                ]}
              />
              <Button variant="secondary" onClick={event}>
                Simula evento Gitea
              </Button>
              {message && <p role="status">{message}</p>}
            </aside>
          </div>
        </>
      )}
      {tab === 'files' && <Files p={p} plan={plan} b={b} />}
      {tab === 'secrets' && (
        <>
          <h3>Riferimenti in .pilot/pilot.yml</h3>
          {plan.refs.map((r) => (
            <div key={r.name} className="project-ref">
              <strong>{r.name}</strong>
              <code>{r.ref}</code>
              {r.item && p.links?.[r.name] && (
                <a href="#/deployment/secrets" className="host-link">
                  {r.item.name} <ArrowRight />
                </a>
              )}
              {ctx.session[0] &&
                ctx.data.vault.items.some(
                  (i) => !i.scope.startsWith('project/'),
                ) && (
                  <Picker
                    className="secret-binding"
                    aria-label={'Associazione ' + r.name}
                    value={p.links?.[r.name] || ''}
                    onValueChange={(id) =>
                      store({ ...p, links: { ...p.links, [r.name]: id } })
                    }
                    options={[
                      ['', 'Secret del progetto'],
                      ...ctx.data.vault.items
                        .filter((i) => !i.scope.startsWith('project/'))
                        .map((i) => [
                          i.id,
                          i.name +
                            ' · ' +
                            (ctx.stacks.find((s) => s.id === i.scope)?.label ||
                              ctx.services.find(
                                (s) => 'service/' + s.id === i.scope,
                              )?.name ||
                              i.scope),
                        ]),
                    ]}
                  />
                )}
              <Badge tone={r.item ? 'success' : 'warning'}>
                {r.item ? 'v' + r.item.version : 'Mancante'}
              </Badge>
            </div>
          ))}
          {!plan.refs.length && <p>Il manifest non richiede secret.</p>}
          <Secrets {...ctx} project={p} />
        </>
      )}
      {tab === 'history' && <History p={p} ctx={ctx} request={request} />}
      {tab === 'settings' && <Settings p={p} plan={plan} store={store} />}
      {pending && (
        <Confirm
          title={'Deploy · ' + p.name + ' #' + pending.number}
          description="Simulazione locale. Il rollback non ripristina dati o volumi."
          action="Simula deploy"
          close={() => review(null)}
          run={() => {
            const next = deploy(p, pending, ctx, outcome)
            store(next)
            notify('')
            select('')
            location.hash = projectLink(p, 'history')
          }}
        >
          <Plan p={p} b={pending} plan={releasePlan(p, pending, ctx)} compact />
          <label>
            Verifica finale
            <Picker
              value={outcome}
              onValueChange={result}
              options={[
                ['healthy', 'Servizio sano'],
                ['failure', 'Verifica fallita'],
                ['irreversible', 'Errore con migrazione irreversibile'],
              ]}
            />
          </label>
        </Confirm>
      )}
    </div>
  )
}

function Plan({ p, b, plan, compact }) {
  const checks = [
    [
      'Workflow e commit',
      b ? p.workflow + ' · ' + short(b.sha) : 'In attesa di Gitea',
      !buildIssue(p, b),
    ],
    [
      'Immagine',
      b?.digest ? b.digest.slice(0, 19) + '…' : 'Digest assente',
      !!b?.digest,
    ],
    [
      'Destinazione',
      plan.host?.name + ' / ' + p.stack,
      p.allowed && plan.host?.stats?.reachable !== false,
    ],
    [
      'Secrets',
      plan.missing.length
        ? plan.missing.map((r) => r.name).join(', ')
        : plan.refs.length + ' richiesti',
      !plan.missing.length,
    ],
    ...plan.groups.map((g) => [
      'Rete condivisa',
      g.ref + ' · ' + g.members.map((c) => c.id).join(', '),
      g.owner?.state === 'running',
    ]),
  ]
  return (
    <div className="deploy-plan">
      {compact ? (
        <p>
          {short(p.live?.sha)} → {short(b.sha)} · {plan.host.name} / {p.stack}
        </p>
      ) : (
        checks.map(([name, value, ok]) => (
          <div key={name} className="plan-row">
            {ok ? <CheckCircle2 /> : <TriangleAlert />}
            <b>{name}</b>
            <span>{value}</span>
          </div>
        ))
      )}
      {!compact && b && !plan.unchanged && (
        <p>
          Release · {short(p.live?.sha)} → {short(b.sha)}
        </p>
      )}
      {plan.versions.map((v) => {
        const old = p.live?.versions.find((x) => x.name === v.name)
        return (v.version && old?.id !== v.id) ||
          (v.version && old?.version !== v.version) ? (
          <p key={v.name}>
            {v.name} · {old ? 'v' + old.version : '—'} → v{v.version}
          </p>
        ) : null
      })}
      <details open={compact}>
        <summary>Ingressi · {plan.routes.length}</summary>
        {plan.routes.map((r) => (
          <p key={r.domain + r.path}>
            {r.domain}
            {r.path} {r.port ? '→ ' + p.stack + ':' + r.port : ''} · {r.action}
          </p>
        ))}
      </details>
      {!compact && (
        <details>
          <summary>Dettagli della release</summary>
          <p>Commit · {b?.sha || '—'}</p>
          <p>Immagine · {b?.digest || '—'}</p>
          <p>Verifica · {p.health} · 60 s · 5 tentativi</p>
          <p>
            Risorse · DNS, TLS, proxy e monitoraggio. Le regole esterne restano
            in sola lettura.
          </p>
          <a href="#/resources/routes/advanced" className="host-link">
            Proxy e stream
          </a>
          {plan.groups.length > 0 && (
            <a href="#/network/shared" className="host-link">
              Reti condivise
            </a>
          )}
        </details>
      )}
      {plan.blockers.map((x) => (
        <p role="status" key={x}>
          {x}
        </p>
      ))}
    </div>
  )
}
function Files({ p, plan, b }) {
  const files = manifests(p, plan.host, b, plan.groups)
  return (
    <>
      <h3>.pilot/ · {short(b?.sha)}</h3>
      <p>
        Anteprima generata dai dati della demo. Gitea Actions esegue
        .gitea/workflows/{p.workflow}.yml.
      </p>
      <ManifestTabs files={files} />
    </>
  )
}
function History({ p, ctx, request }) {
  return (
    <>
      <h3>Deploy e ripristini</h3>
      {!p.history.length && <p>Nessun deploy registrato.</p>}
      {p.history.map((h) => {
        const b = p.builds.find((x) => x.delivery === h.delivery)
        const plan = releasePlan(p, b, ctx)
        return (
          <article key={h.date} className="mg-item">
            <div className="mg-title">
              <strong>
                #{h.number} · {short(h.sha)} · {date(h.date)}
              </strong>
              <Badge tone={h.status === 'Sano' ? 'success' : 'warning'}>
                {h.status}
              </Badge>
            </div>
            <p>
              {h.mode === 'auto' ? 'Automatico' : 'Manuale'} · {h.digest}
            </p>
            {h.restored && <p>Release ripristinata · {short(h.restored)}</p>}
            <details>
              <summary>Registro del deploy</summary>
              <p>{h.sha}</p>
              {h.versions.map((v) => (
                <p key={v.name}>
                  {v.ref} · v{v.version}
                </p>
              ))}
              {h.routes?.map((r) => (
                <p key={r.domain + r.path}>
                  {r.domain}
                  {r.path} · {r.action}
                </p>
              ))}
              {h.log.map((l) => (
                <p key={l}>{l}</p>
              ))}
            </details>
            {h.status === 'Sano' && b && !plan.unchanged && (
              <Button
                variant="secondary"
                disabled={!!plan.blockers.length}
                onClick={() => request(b)}
              >
                Ridistribuisci #{h.number}
              </Button>
            )}
          </article>
        )
      })}
      <h3>Build Gitea</h3>
      {p.builds.map((b) => (
        <div className="project-ref" key={b.delivery}>
          <strong>
            #{b.number} · {short(b.sha)}
          </strong>
          <span>{date(b.date)}</span>
          <span>{buildIssue(p, b) || 'Riuscita'}</span>
        </div>
      ))}
      {p.legacy && (
        <details>
          <summary>Revisioni manuali precedenti</summary>
          <p>
            {p.legacy.repo} · {p.legacy.path} · {p.legacy.revision}
          </p>
          {p.legacy.history.map((h) => (
            <p key={h.date}>
              {date(h.date)} · {h.revision} · {h.refs.join(', ')}
            </p>
          ))}
        </details>
      )}
    </>
  )
}
function Settings({ p, plan, store }) {
  return (
    <>
      <h3>Autorizzazioni Pilot</h3>
      <p>
        Queste scelte sono salvate fuori dal repository. Il manifest non può
        estenderle.
      </p>
      <div className="project-ref">
        <ShieldCheck />
        <strong>
          {plan.host.name} / {p.stack}
        </strong>
        <span>Compose · npm-core · {new URL(p.health).hostname}</span>
      </div>
      <label className="mg-toggle">
        <input
          type="checkbox"
          checked={p.allowed}
          onChange={(e) => store({ ...p, allowed: e.target.checked })}
        />
        Consenti il deploy su questa destinazione
      </label>
      <label className="mg-toggle">
        <input
          type="checkbox"
          checked={p.resources !== false}
          onChange={(e) => store({ ...p, resources: e.target.checked })}
        />
        Consenti DNS, certificati e proxy per{' '}
        {Array.from(new Set(plan.routes.map((r) => r.domain))).join(', ')}
      </label>
      <label className="mg-toggle">
        <input
          type="checkbox"
          checked={p.auto}
          onChange={(e) => store({ ...p, auto: e.target.checked })}
        />
        Deploy automatico dopo una build verificata
      </label>
      <p>
        Rollback su errore · {p.rollback ? 'attivo' : 'disattivato'} · Notifiche
        Telegram simulate.
      </p>
    </>
  )
}

export function ProjectNav({ p, tab, badge, host, missing }) {
  return (
    <>
      {' '}
      <a className="host-link" href="#/deployment/projects">
        <ArrowLeft />
        Tutti i progetti
      </a>
      <div className="mg-title project-head">
        <div className="mg-line">
          <h2>{p.name}</h2>
          {badge}
        </div>
        <div className="mg-line">
          <GitBranch />
          {p.branch}
          <span>·</span>
          <Server />
          {host} / {p.stack}
        </div>
      </div>
      <div className="project-tabs">
        {Object.entries(sections).map(([id, label]) => (
          <a
            key={id}
            href={projectLink(p, id)}
            aria-current={tab === id ? 'page' : undefined}
          >
            {label}
            {id === 'secrets' && missing > 0 ? ' (' + missing + ')' : ''}
          </a>
        ))}
      </div>
    </>
  )
}

export function ManifestTabs({ files }) {
  const [selected, open] = useState('pilot.yml')
  const file = Object.hasOwn(files, selected) ? selected : 'pilot.yml'
  return (
    <div className="project-files">
      <div>
        {Object.keys(files).map((name) => (
          <button
            key={name}
            aria-pressed={name === file}
            onClick={() => open(name)}
          >
            <FileCode2 />
            {name}
          </button>
        ))}
      </div>
      <pre>{files[file]}</pre>
    </div>
  )
}
