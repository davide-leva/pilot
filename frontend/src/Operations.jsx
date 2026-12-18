import { Recovery } from './Recovery'
import React, { useEffect, useState } from 'react'
import { Alert, Badge, Button } from '@avel/ui'
import { ClipboardCheck, History } from 'lucide-react'
import { Review } from './Review'
import { agents, operations, prepareCheck, decidePlan, reviews } from './api'
import { Picker } from './Picker'
import './operations.css'

const states = {
  planned: 'Da confermare',
  queued: 'In coda',
  running: 'In corso',
  retrying: 'Nuovo tentativo',
  verified: 'Verificato',
  completed: 'Completato',
  cancelled: 'Annullato',
  expired: 'Scaduto',
  obsolete: 'Obsoleto',
  failed: 'Fallito',
}
const commands = {
  'docker.update': 'Aggiornamento immagine',
  'docker.start': 'Avvio',
  'docker.stop': 'Arresto',
  'docker.restart': 'Riavvio',
}
const active = ['queued', 'running', 'retrying', 'verified']
const date = (value) => new Date(value).toLocaleString('it-IT')

export function Operations({ initialHost, planId, embedded = false }) {
  const [hosts, setHosts] = useState([])
  const [selected, select] = useState(initialHost)
  const [proposals, setProposals] = useState([])
  const [rows, setRows] = useState(null)
  const [error, setError] = useState('')
  const [loadError, setLoadError] = useState('')
  const [busy, setBusy] = useState(false)
  const [version, refresh] = useState(0)
  useEffect(() => {
    let live = true,
      timer
    async function read() {
      let delay = 5000
      try {
        const [nodes, items, other] = await Promise.all([
          agents(),
          operations(),
          reviews(),
        ])
        if (!live) return
        setHosts(nodes.filter((h) => h.capabilities.includes('inventory.v1')))
        if (planId)
          items.sort(
            (a, b) => Number(b.id === planId) - Number(a.id === planId),
          )
        setProposals(embedded ? other.filter((x) => x.id === planId) : other)
        setRows(embedded ? items.filter((x) => x.id === planId) : items)
        setLoadError('')
        if (items.some((p) => active.includes(p.state))) delay = 1200
      } catch (err) {
        if (live) setLoadError(err.message)
      } finally {
        if (live) timer = setTimeout(read, delay)
      }
    }
    read()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [version, planId, embedded])
  async function submit(action) {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await action()
    } catch (err) {
      setError(err.message)
    } finally {
      refresh((v) => v + 1)
      setBusy(false)
    }
  }
  const host =
    hosts.find((h) => String(h.host_id) === String(selected)) ||
    (selected ? null : hosts[0])
  return (
    <main className="wrap plans">
      {!embedded && (
        <>
          <div className="heading">
            <div>
              <h1>Piani e job</h1>
              <p>
                Controlla le destinazioni e gli effetti prima di confermare un
                piano.
              </p>
            </div>
          </div>
          <Recovery />
          <section className="panel plan">
            <h2>
              <ClipboardCheck />
              Verifica inventario
            </h2>
            <p>
              Confronta l’identità dell’agent, l’indirizzo e le interfacce con
              il prossimo campione. L’operazione è in sola lettura.
            </p>
            <div className="plan-row">
              <Picker
                aria-label="Host da verificare"
                value={host?.host_id ?? ''}
                options={hosts.map((h) => [
                  h.host_id,
                  h.hostname +
                    ' · #' +
                    h.host_id +
                    (h.online ? '' : ' · Offline'),
                ])}
                onValueChange={select}
              />
              <Button
                disabled={!host?.online || busy || !!loadError}
                onClick={() => submit(() => prepareCheck(host.host_id))}
              >
                Prepara piano
              </Button>
            </div>
            {rows && !hosts.length && (
              <p>Nessun agent con inventario disponibile.</p>
            )}
          </section>
        </>
      )}
      {(error || loadError) && (
        <Alert tone="danger">{error || loadError}</Alert>
      )}
      {!embedded && (
        <h2>
          <History />
          Operazioni recenti
        </h2>
      )}
      {!rows && !loadError && <p>Caricamento…</p>}
      {proposals
        .filter((p) => p.id === planId)
        .map((p) => (
          <Review key={p.id} selected review={p} busy={busy} submit={submit} />
        ))}
      {rows?.length === 0 && !proposals.length && (
        <p>
          {embedded
            ? 'Piano non più disponibile.'
            : 'Non hai ancora preparato piani.'}
        </p>
      )}
      {rows?.map((p) => {
        const planned = p.state === 'planned'
        const running = active.includes(p.state)
        return (
          <article className="panel plan" key={p.id}>
            {p.id === planId && (
              <strong className="server-note">Piano selezionato</strong>
            )}
            <div className="plan-row">
              <h2>
                {p.hostname} · {commands[p.action] || 'Verifica inventario'}
                {p.docker?.stack && ' · ' + p.docker.stack}
                {p.docker?.service && ' · Servizio #' + p.docker.service}
              </h2>
              <Badge
                tone={
                  p.state === 'completed'
                    ? 'success'
                    : p.state === 'failed'
                      ? 'danger'
                      : planned || running
                        ? 'warning'
                        : 'neutral'
                }
              >
                {states[p.state]}
              </Badge>
            </div>
            <p>
              Host #{p.host_id} · {p.address || 'IP non disponibile'} ·{' '}
              {p.interfaces} interfacce · Agent {p.agent_version}
            </p>
            <p className="server-note">
              Piano {p.version.slice(0, 8)} · {date(p.created_at)}
              {p.job_id && ' · Job #' + p.job_id}
              {p.attempt > 0 &&
                ' · Tentativo ' + p.attempt + (p.docker ? '' : '/3')}
            </p>
            {p.proposed_by === 'autonomous' ? (
              <p>Riavvio automatico preautorizzato</p>
            ) : (
              p.proposed_by && (
                <p>
                  Proposto da{' '}
                  {p.proposed_by === 'chat' ? 'Copilot' : p.proposed_by} ·
                  Ripristino manuale
                </p>
              )
            )}
            {p.state === 'completed' &&
              ['docker.start', 'docker.restart', 'docker.update'].includes(
                p.action,
              ) &&
              (p.checks?.length ? (
                p.checks.map((c) => (
                  <Alert
                    key={c.service_id}
                    title={c.name}
                    tone={c.status === 'up' ? 'success' : 'warning'}
                  >
                    {c.status === 'up'
                      ? 'Servizio raggiungibile dopo il job.'
                      : ['down', 'error'].includes(c.status)
                        ? 'Job completato, servizio irraggiungibile. Controlla i log e la destinazione del proxy.'
                        : c.status === 'unverified'
                          ? 'Nessuna prova HTTP. Verifica gli indirizzi autorizzati del monitor.'
                          : c.status === 'maintenance'
                            ? 'Servizio in manutenzione.'
                            : 'Job completato. In attesa di una verifica HTTP aggiornata.'}
                  </Alert>
                ))
              ) : (
                <p>
                  Stato Docker verificato. Nessun servizio associato per la
                  verifica HTTP.
                </p>
              ))}
            {p.docker?.update && (
              <div>
                <p>
                  {p.docker.update.image} ·{' '}
                  {p.docker.update.current.slice(7, 19)} →{' '}
                  {p.docker.update.digest.slice(7, 19)}
                </p>
                {p.docker.update.dependents?.map((d) => (
                  <p key={d.id}>
                    Rete condivisa · {d.name} ·{' '}
                    {d.state === 'running'
                      ? 'Arresto e riavvio dopo verifica della rete'
                      : 'Resta fermo'}
                  </p>
                ))}
              </div>
            )}
            {p.docker && (
              <ol>
                {p.docker.steps.map((step, i) => (
                  <li className="plan-row" key={step.id}>
                    <span>
                      {i + 1}. {step.name} · {step.id.slice(0, 12)}
                      {step.owner && ' · Rete di ' + step.owner.slice(0, 12)}
                    </span>
                    <strong>
                      {p.results[i] === 'completed'
                        ? 'Verificato'
                        : p.results[i] === 'unknown'
                          ? 'Da verificare'
                          : p.results[i] === 'failed'
                            ? 'Fallito'
                            : running &&
                                p.dispatched_at &&
                                i === p.results.length
                              ? 'In corso'
                              : planned
                                ? step.state
                                : running
                                  ? 'In attesa'
                                  : 'Non eseguito'}
                    </strong>
                  </li>
                ))}
              </ol>
            )}
            {planned ? (
              <p>
                Scade il {date(p.expires_at)}.{' '}
                {p.docker
                  ? 'La conferma esegue il comando sui container elencati, in ordine. I servizi potrebbero diventare irraggiungibili.'
                  : 'La conferma avvia la verifica di questo host senza modificare la configurazione.'}
              </p>
            ) : (
              <p>{p.message}</p>
            )}
            {running && (
              <progress aria-label="Avanzamento" max="100" value={p.progress} />
            )}
            {(planned ||
              (running && !p.dispatched_at && p.state !== 'verified')) && (
              <div className="actions">
                {planned && (
                  <Button
                    disabled={busy || !!loadError}
                    onClick={() => submit(() => decidePlan(p))}
                  >
                    Conferma piano
                  </Button>
                )}
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={() => submit(() => decidePlan(p, true))}
                >
                  {planned ? 'Annulla piano' : 'Annulla job'}
                </Button>
              </div>
            )}
            <details>
              <summary>Cronologia · {p.events.length}</summary>
              {p.events.map((ev) => (
                <div key={ev.id} className="plan-event">
                  <small>
                    {date(ev.occurred_at)} · {ev.actor}
                  </small>
                  <span>{ev.message}</span>
                </div>
              ))}
            </details>
          </article>
        )
      })}
      {proposals
        .filter((p) => p.id !== planId)
        .map((p) => (
          <Review key={p.id} review={p} busy={busy} submit={submit} />
        ))}
    </main>
  )
}
