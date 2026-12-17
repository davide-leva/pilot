import React, { useEffect, useState } from 'react'
import { Alert, Badge, Button } from '@avel/ui'
import { GitBranch, RefreshCw } from 'lucide-react'
import { projectList } from './api'
import './secrets.css'

export function ServerProjects() {
  const [projects, setProjects] = useState(null)
  const [error, fail] = useState('')
  const [busy, wait] = useState(false)
  async function reload() {
    wait(true)
    fail('')
    try {
      setProjects(await projectList())
    } catch (e) {
      setProjects(null)
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  useEffect(() => {
    reload()
  }, [])
  return (
    <main className="wrap secret-page">
      <div className="heading">
        <div>
          <h1>Progetti</h1>
          <p>
            Controlla i permessi, l’esito di Gitea Actions e le immagini
            verificate per ogni progetto.
          </p>
        </div>
        <Button variant="secondary" disabled={busy} onClick={reload}>
          <RefreshCw /> {busy ? 'Verifica…' : 'Aggiorna'}
        </Button>
      </div>
      {error && <Alert tone="danger">{error}</Alert>}
      {projects?.length === 0 && (
        <p>
          Nessun repository collegato. Configura PILOT_PROJECTS sul server e
          aggiungi le credenziali in Secrets.
        </p>
      )}
      {projects?.map((project) => (
        <Project key={project.policy.Name} project={project} />
      ))}
    </main>
  )
}

function Project({ project }) {
  const {
    repo,
    policy,
    sha,
    received_at,
    issue,
    builds,
    versions,
    blockers,
    inventory_known,
    observed_image,
  } = project
  const [selection, select] = useState(null)
  const release =
    builds.find(
      (b) =>
        b.run_id === selection?.run_id &&
        b.attempt === selection?.attempt &&
        b.sha === selection?.sha,
    ) || builds.find((b) => b.status === 'verified' && b.current_policy)
  const secrets = Object.entries(policy.Secrets || {})
  return (
    <article className="panel secret-card">
      <h2>
        <GitBranch />
        {repo}
        <Badge tone="neutral">{policy.Branch}</Badge>
      </h2>
      {sha ? (
        <p>
          Ultimo push verificato il{' '}
          {new Date(received_at).toLocaleString('it-IT')} · <code>{sha}</code>
        </p>
      ) : (
        <p>In attesa del primo push firmato.</p>
      )}
      {issue ? (
        <Alert tone="danger">{issue}</Alert>
      ) : (
        sha && (
          <p>
            Il manifest e Compose in <code>.pilot/</code> rispettano i permessi
            del progetto a questo commit.
          </p>
        )
      )}
      <details>
        <summary>Repository e permessi</summary>
        {[
          ['Webhook', '/api/projects/' + policy.Name + '/gitea'],
          ['Workflow', policy.Workflow + '.yml'],
          ['Host', policy.Host],
          ['Stack', policy.Stack],
          ['Servizio', policy.Service],
          ['Immagine', policy.Image],
          [
            'Porta TCP',
            policy.Publish
              ? policy.Publish + ' → ' + policy.Port
              : 'Nessuna pubblicazione',
          ],
          [
            'Proxy',
            policy.Domain
              ? policy.Domain +
                ' → ' +
                policy.Service +
                ':' +
                policy.Port +
                ' · ' +
                policy.Provider
              : 'Nessuno',
          ],
          ['Monitoraggio', policy.Monitor ? 'Ogni minuto' : 'Disattivato'],
          [
            'Controllo di salute',
            policy.Healthcheck ? '5 tentativi · 60 secondi' : 'Disattivato',
          ],
          [
            'Ripristino automatico',
            policy.Rollback ? 'Consentito' : 'Disattivato',
          ],
          ['Operazioni Docker', 'Compose senza mount né privilegi'],
        ].map(([label, value]) => (
          <div key={label} className="secret-binding">
            <span>{label}</span>
            <code>{value}</code>
          </div>
        ))}
      </details>
      <h3>Build e release</h3>
      {!builds.length && <p>In attesa della prima build di Gitea Actions.</p>}
      {builds.map((build) => (
        <div
          key={build.run_id + '-' + build.attempt}
          className="secret-binding"
        >
          <div>
            <b>
              #{build.run_id} ·{' '}
              {build.status === 'verified'
                ? 'Release verificata'
                : build.status === 'failed'
                  ? 'Build fallita'
                  : 'Verifica bloccata'}
            </b>
            <p>
              <code>{build.sha.slice(0, 12)}</code> ·{' '}
              {new Date(build.received_at).toLocaleString('it-IT')}
            </p>
            {build.issue && <Alert tone="danger">{build.issue}</Alert>}
            {!build.current_policy && (
              <p>I permessi sono cambiati. Serve una nuova build.</p>
            )}
          </div>
          {build.compose && (
            <Button
              variant="secondary"
              aria-pressed={release === build}
              onClick={() => select(build)}
            >
              {release === build ? 'In anteprima' : 'Anteprima'}
            </Button>
          )}
        </div>
      ))}
      {release?.compose && (
        <>
          <h3>Anteprima della release #{release.run_id}</h3>
          <p>
            Commit <code>{release.sha}</code>
          </p>
          <p>
            Destinazione{' '}
            <b>
              {policy.Host} / {policy.Stack}
            </b>
          </p>
          {inventory_known && (
            <p>
              {observed_image ? (
                <>
                  Immagine attuale <code>{observed_image}</code>
                </>
              ) : (
                'Il servizio verrà creato.'
              )}
            </p>
          )}
          <pre className="project-compose">{release.compose}</pre>
        </>
      )}
      <h3>Secret richiesti</h3>
      {!secrets.length && <p>Il progetto non richiede secret.</p>}
      {secrets.map(([name, ref]) => (
        <div className="secret-binding" key={name}>
          <code>{name}</code>
          <code>{ref}</code>
          <Badge tone="neutral">
            {versions[name] ? 'v' + versions[name] : 'Mancante'}
          </Badge>
        </div>
      ))}
      {!!secrets.length && (
        <p>
          <a className="host-link" href="#/deployment/secrets">
            Apri Secrets
          </a>
        </p>
      )}
      {(!!blockers.length || !release?.compose) && (
        <>
          <h3>Deploy bloccato</h3>
          <ul>
            {!release?.compose && (
              <li>Manca una release verificata con i permessi attuali.</li>
            )}
            {blockers.map((reason) => (
              <li key={reason}>{reason}</li>
            ))}
          </ul>
        </>
      )}
    </article>
  )
}
