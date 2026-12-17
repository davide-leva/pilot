import React, { useEffect, useState } from 'react'
import { Operations } from './Operations'
import {
  Badge,
  Button,
  Dialog,
  DialogTitle,
  DialogDescription,
  DialogContent,
} from '@avel/ui'
import { planStream } from './api'

export function usePlanStream(id) {
  const [plans, setPlans] = useState([])
  useEffect(() => {
    setPlans([])
    if (!id) return
    const controller = new AbortController()
    const { signal } = controller
    let retry
    async function connect() {
      try {
        const stream = await planStream(id, signal)
        let pending = ''
        for await (const chunk of stream.pipeThrough(new TextDecoderStream())) {
          if (signal.aborted) return
          const frames = (pending + chunk).split(/\r?\n\r?\n/)
          pending = frames.pop()
          for (const frame of frames) {
            if (frame.startsWith('data: ')) setPlans(JSON.parse(frame.slice(6)))
          }
        }
      } catch {
        // Reconnecting fetches a complete snapshot.
      }
      if (!signal.aborted) {
        setPlans(null)
        retry = setTimeout(connect, 3000)
      }
    }
    connect()
    return () => {
      controller.abort()
      clearTimeout(retry)
    }
  }, [id])
  return plans
}

const labels = {
  planned: 'Da confermare',
  queued: 'In coda',
  running: 'In corso',
  retrying: 'Nuovo tentativo',
  verified: 'Verificato',
  completed: 'Job completato',
  healthy: 'Release sana',
  cancelled: 'Annullato',
  stale: 'Non più valido',
  obsolete: 'Da ripianificare',
  expired: 'Scaduto',
  failed: 'Fallito',
  rolled_back: 'Ripristino verificato',
  manual: 'Intervento richiesto',
  blocked: 'Bloccato',
  superseded: 'Superato',
}
export function PlanStatus({ plan, offline, canReview, send, busy }) {
  const [open, show] = useState(false)
  if (offline)
    return <small>Connessione interrotta. Recupero lo stato del piano…</small>
  if (!plan) return null
  return (
    <div className="ai-plan" role="status">
      <Badge
        tone={['failed', 'blocked'].includes(plan.state) ? 'danger' : 'info'}
      >
        {labels[plan.state] || plan.state}
      </Badge>
      {canReview && (
        <>
          <Button size="sm" variant="secondary" onClick={() => show(true)}>
            {plan.state === 'planned' ? 'Esamina piano' : 'Dettagli operazione'}
          </Button>
          <Dialog open={open} onOpenChange={show}>
            <DialogContent
              style={{
                maxHeight: '85dvh',
                overflowY: 'auto',
                maxWidth: 'min(760px,94vw)',
              }}
            >
              <DialogTitle>Operazione proposta da Pilot</DialogTitle>
              <DialogDescription>
                Controlla la destinazione, le modifiche previste e le verifiche
                di servizio.
              </DialogDescription>
              {open && <Operations key={plan.id} embedded planId={plan.id} />}
              <Button variant="secondary" onClick={() => show(false)}>
                Torna alla chat
              </Button>
            </DialogContent>
          </Dialog>
        </>
      )}
      {plan.job_id && <strong>Job #{plan.job_id}</strong>}
      {plan.summary && (
        <section className="ai-outcome">
          <strong>Esito dell’intervento</strong>
          <p>{plan.summary}</p>
          <small>
            Verifica del{' '}
            {new Date(plan.outcome.observed_at).toLocaleString('it-IT')}
          </small>
        </section>
      )}
      {plan.state === 'completed' &&
        ['docker.start', 'docker.restart', 'docker.update'].includes(
          plan.action,
        ) &&
        (plan.checks?.length ? (
          [
            <strong key="live">Stato attuale</strong>,
            ...plan.checks.map((c) => (
              <p key={c.service_id}>
                <strong>{c.name}</strong> ·{' '}
                {c.status === 'up'
                  ? 'Servizio raggiungibile.'
                  : ['down', 'error'].includes(c.status)
                    ? 'Servizio irraggiungibile. Controlla log e proxy.'
                    : c.status === 'unverified'
                      ? 'Nessuna prova HTTP. Verifica gli indirizzi autorizzati del monitor.'
                      : c.status === 'maintenance'
                        ? 'Servizio in manutenzione.'
                        : 'Verifica HTTP in attesa di dati aggiornati.'}
                {send && c.status !== 'up' && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={busy}
                    onClick={() => send('/diagnosi ' + c.service_id)}
                  >
                    Approfondisci
                  </Button>
                )}
              </p>
            )),
          ]
        ) : (
          <p>
            Nessun servizio associato. La raggiungibilità resta da verificare.
          </p>
        ))}
    </div>
  )
}
