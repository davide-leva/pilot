import React, { useEffect, useState } from 'react'
import { Alert, Badge, Button } from '@avel/ui'
import { ClipboardCheck, History } from 'lucide-react'
import { agents, operations, prepareCheck, decidePlan } from './api'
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
const active = ['queued', 'running', 'retrying', 'verified']
const date = (value) => new Date(value).toLocaleString('it-IT')

export function Operations({ initialHost }) {
  const [hosts, setHosts] = useState([])
  const [selected, select] = useState(initialHost)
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
        const [nodes, items] = await Promise.all([agents(), operations()])
        if (!live) return
        setHosts(nodes.filter((h) => h.capabilities.includes('inventory.v1')))
        setRows(items)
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
  }, [version])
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
      <div className="heading">
        <div>
          <h1>Piani e job</h1>
          <p>
            Prepara una verifica e controlla il piano prima di autorizzarla.
          </p>
        </div>
      </div>
      <section className="panel plan">
        <h2>
          <ClipboardCheck />
          Verifica inventario
        </h2>
        <p>
          Confronta l’identità dell’agent, l’indirizzo e le interfacce con il
          prossimo campione. L’operazione è in sola lettura.
        </p>
        <div className="plan-row">
          <Picker
            aria-label="Host da verificare"
            value={host?.host_id ?? ''}
            options={hosts.map((h) => [
              h.host_id,
              h.hostname + ' · #' + h.host_id + (h.online ? '' : ' · Offline'),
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
      {(error || loadError) && (
        <Alert tone="danger">{error || loadError}</Alert>
      )}
      <h2>
        <History />
        Operazioni recenti
      </h2>
      {!rows && !loadError && <p>Caricamento…</p>}
      {rows?.length === 0 && <p>Non hai ancora preparato piani.</p>}
      {rows?.map((p) => {
        const planned = p.state === 'planned'
        const running = active.includes(p.state)
        return (
          <article className="panel plan" key={p.id}>
            <div className="plan-row">
              <h2>{p.hostname} · Verifica inventario</h2>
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
              {p.attempt > 0 && ' · Tentativo ' + p.attempt + '/3'}
            </p>
            {planned ? (
              <p>
                Scade il {date(p.expires_at)}. La conferma avvia la verifica di
                questo host senza modificare la configurazione.
              </p>
            ) : (
              <p>{p.message}</p>
            )}
            {running && (
              <progress aria-label="Avanzamento" max="100" value={p.progress} />
            )}
            {(planned || (running && p.state !== 'verified')) && (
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
    </main>
  )
}
