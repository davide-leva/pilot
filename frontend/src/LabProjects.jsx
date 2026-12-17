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
            <h3>Deploy bloccato</h3>
            <p>
              Gitea nel lab comunica l’esito dei singoli job. Per creare una
              release, Pilot deve verificare l’intero workflow e il digest
              dell’immagine.
            </p>
          </article>
        ),
      )}
    </main>
  )
}
