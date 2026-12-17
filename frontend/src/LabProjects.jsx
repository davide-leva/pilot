import React, { useEffect, useState } from 'react'
import { Alert, Badge, Button } from '@avel/ui'
import { GitBranch, RefreshCw } from 'lucide-react'
import { labProjects } from './api'
import './secrets.css'

export function LabProjects() {
  const [projects, setProjects] = useState(null)
  const [error, fail] = useState('')
  const [busy, wait] = useState(false)
  async function reload() {
    wait(true)
    fail('')
    try {
      setProjects(await labProjects())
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
            Anteprima dell’ultimo push firmato ricevuto da Gitea nel
            laboratorio.
          </p>
        </div>
        <Button variant="secondary" disabled={busy} onClick={reload}>
          <RefreshCw /> {busy ? 'Verifica…' : 'Aggiorna'}
        </Button>
      </div>
      {error && <Alert tone="danger">{error}</Alert>}
      {projects?.length === 0 && (
        <p>In attesa del primo push verificato su main.</p>
      )}
      {projects?.map(
        ({
          builds,
          repo,
          repo_id,
          sha,
          received_at,
          issue,
          policy,
          secret_present,
        }) => (
          <article className="panel secret-card" key={repo_id}>
            <h2>
              <GitBranch />
              {repo}
              <Badge tone="neutral">{policy.Branch}</Badge>
            </h2>
            <p>
              Push verificato il {new Date(received_at).toLocaleString('it-IT')}
            </p>
            <code>{sha}</code>
            <h3>Verifica dei file</h3>
            {issue ? (
              <Alert tone="danger">{issue}</Alert>
            ) : (
              <p>
                Il manifest e Compose in <code>.pilot/</code> rispettano i
                permessi del progetto a questo commit.
              </p>
            )}
            <h3>Permessi definiti in Pilot</h3>
            {[
              ['Workflow', policy.Workflow],
              ['Host', policy.Host],
              ['Stack', policy.Stack],
              ['Immagine', policy.Image],
              [policy.Variable, policy.Ref],
            ].map(([label, value]) => (
              <div key={label} className="secret-binding">
                <span>{label}</span>
                <code>{value}</code>
              </div>
            ))}
            <p>
              {secret_present ? (
                'Il secret è presente in Pilot.'
              ) : (
                <>
                  Manca il secret per {policy.Variable}.{' '}
                  <a className="host-link" href="#/deployment/secrets">
                    Apri Secrets
                  </a>
                </>
              )}
            </p>
            <h3>Build e release</h3>
            {!builds.length && (
              <p>In attesa della prima build di Gitea Actions.</p>
            )}
            {builds.map((build) => (
              <details
                key={build.run_id + '-' + build.attempt}
                open={build === builds[0]}
              >
                <summary>
                  #{build.run_id} ·{' '}
                  {build.status === 'verified'
                    ? 'Release verificata'
                    : build.status === 'failed'
                      ? 'Build fallita'
                      : 'Verifica bloccata'}{' '}
                  · {build.sha.slice(0, 12)}
                </summary>
                <p>
                  Commit <code>{build.sha}</code>
                </p>
                {build.issue && <Alert tone="danger">{build.issue}</Alert>}
                {build.digest && (
                  <code>
                    {build.image}@{build.digest}
                  </code>
                )}
                {!build.current_policy && (
                  <p>
                    I permessi del progetto sono cambiati. Serve una nuova
                    verifica.
                  </p>
                )}
              </details>
            ))}
          </article>
        ),
      )}
    </main>
  )
}
