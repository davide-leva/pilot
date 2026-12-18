import React, { useEffect, useState } from 'react'
import {
  Alert,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  FormField,
  Input,
} from '@avel/ui'
import { ShieldCheck } from 'lucide-react'
import { recoverySnapshot, recoveryChange } from './api'
import { Picker } from './Picker'

const outcomes = {
  recovered: 'Disponibilità confermata',
  failed: 'Riavvio non completato',
  cancelled: 'Annullato',
  unverified: 'Disponibilità da verificare',
}
function Incident({ run }) {
  const { samples, host, logs, deployment, operation } = run.evidence
  const failures = samples.filter((s) => s.status === 'down').length
  const percent = (v) => (typeof v === 'number' ? Math.round(v) + '%' : 'n.d.')
  return (
    <details>
      <summary>
        Servizio #{run.service_id} ·{' '}
        {new Date(run.created_at).toLocaleString('it-IT')} ·{' '}
        {outcomes[run.result] || 'Verifica in corso'}
      </summary>
      <p>
        {failures === samples.length
          ? 'Il servizio non risponde. Controlla la rete e il processo nel container.'
          : failures
            ? 'Le risposte del servizio sono intermittenti.'
            : 'Il servizio risponde con errori del server. Controlla l’applicazione e le sue dipendenze.'}
      </p>
      <p>
        Controlli HTTP ·{' '}
        {samples
          .map((s) =>
            s.code ? s.code + ' (' + s.ms + ' ms)' : 'nessuna risposta',
          )
          .join(' → ')}
      </p>
      <p>
        Host #{run.host_id} · CPU {percent(host?.cpu)} · RAM{' '}
        {percent(host?.memory)} · Disco {percent(host?.disk)}
      </p>
      <p>
        Log host degli ultimi 10 minuti (fino a 100 eventi) ·{' '}
        {logs
          ? Object.entries(logs)
              .map(([k, v]) => k + ' × ' + v)
              .join(', ') || 'Nessun evento'
          : 'Archivio non disponibile'}
      </p>
      <p>
        Modifiche nei 30 minuti precedenti ·{' '}
        {deployment
          ? 'Deploy ' +
            deployment.state +
            ' alle ' +
            new Date(deployment.at).toLocaleTimeString('it-IT')
          : 'Nessun deploy correlato'}{' '}
        ·{' '}
        {operation
          ? operation.action + ' ' + operation.state
          : 'Nessuna operazione diretta'}
      </p>
      <p>
        Piano {run.operation_id} · {run.state}
      </p>
    </details>
  )
}
export function Recovery() {
  const [data, setData] = useState(null),
    [error, setError] = useState(''),
    [open, setOpen] = useState(false),
    [busy, setBusy] = useState(false),
    [selection, select] = useState(''),
    [revision, refresh] = useState(0)
  useEffect(() => {
    let live = true,
      timer
    async function read() {
      try {
        const next = await recoverySnapshot()
        if (live) {
          setData(next)
          setError('')
        }
      } catch (e) {
        if (live) setError(e.message)
      } finally {
        if (live && !open) timer = setTimeout(read, 15000)
      }
    }
    if (!open) read()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [revision, open])
  const matches = (a, b) =>
    a.service_id === b.service_id &&
    a.container === b.container &&
    a.host_id === b.host_id &&
    a.target === b.target
  const targets =
    data?.targets.filter(
      (t) =>
        !data.rules.some(
          (r) =>
            r.service_id === t.service_id ||
            (r.container === t.container && r.host_id === t.host_id),
        ),
    ) || []
  const chosen = targets.find((t) => String(t.service_id) === selection)
  async function save(payload) {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await recoveryChange(payload)
      setOpen(false)
      refresh((v) => v + 1)
    } catch (e) {
      setError(e.message)
    } finally {
      setBusy(false)
    }
  }
  function submit(e) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const failures = Number(form.get('failures')),
      cooldown = Number(form.get('cooldown'))
    if (
      !Number.isInteger(failures) ||
      failures < 3 ||
      failures > 10 ||
      !Number.isInteger(cooldown) ||
      cooldown < 15 ||
      cooldown > 1440
    ) {
      setError('Indica da 3 a 10 errori e un intervallo da 15 a 1440 minuti.')
      return
    }
    if (!chosen) return
    const { service_id, host_id, container, target } = chosen
    save({
      action: 'enable',
      service_id,
      host_id,
      container,
      target,
      failures,
      cooldown,
      channel: form.get('channel'),
    })
  }
  return (
    <section className="panel plan">
      <div className="plan-row">
        <h2>
          <ShieldCheck />
          Ripristino automatico
        </h2>
        <Button
          disabled={!data || busy}
          onClick={() => {
            select(String(targets[0]?.service_id || ''))
            setError('')
            setOpen(true)
          }}
        >
          Configura ripristino
        </Button>
      </div>
      {!open && error && <Alert>{error}</Alert>}
      {data && !data.rules.length && (
        <p>
          Nessun riavvio autorizzato. Pilot continua a monitorare i servizi.
        </p>
      )}
      {data?.rules.map((r) => (
        <div key={r.id} className="plan-row">
          <div>
            <strong>
              {r.name || 'Servizio #' + r.service_id} ·{' '}
              {r.eligible && data.targets.some((t) => matches(r, t))
                ? 'Attiva'
                : 'Destinazione non disponibile'}
            </strong>
            <p>
              Host #{r.host_id} · {r.container.slice(0, 12)} · {r.failures}{' '}
              errori · attesa minima {r.cooldown} min · {r.channel}
            </p>
          </div>
          <Button
            disabled={busy}
            onClick={() => save({ action: 'pause', id: r.id })}
          >
            Sospendi
          </Button>
        </div>
      ))}
      {data?.runs.map((run) => (
        <Incident key={run.operation_id} run={run} />
      ))}
      {open && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!busy) setOpen(v)
          }}
        >
          <DialogContent>
            <DialogTitle>Autorizza un riavvio automatico</DialogTitle>
            <DialogDescription>
              Pilot può riavviare un solo container per incidente se i controlli
              HTTP falliscono per problemi di connessione o errori 5xx. Dopo il
              riavvio attende due controlli riusciti e registra l’esito nelle
              notifiche.
            </DialogDescription>
            {!chosen ? (
              <>
                <p>
                  Nessuna nuova destinazione disponibile. Associa il servizio a
                  un container locale in esecuzione e verifica che sia fuori
                  manutenzione.
                </p>
                <p>
                  Il server deve autorizzare l’URL in{' '}
                  <code>PILOT_MONITOR_URLS</code> e la coppia host/ID completo
                  del container in <code>PILOT_AUTONOMOUS_TARGETS</code>.
                </p>
                <Button onClick={() => setOpen(false)}>Chiudi</Button>
              </>
            ) : (
              <form className="plan" noValidate onSubmit={submit}>
                <FormField label="Servizio">
                  <Picker
                    value={selection}
                    onValueChange={select}
                    options={targets.map((t) => [
                      String(t.service_id),
                      t.name + ' · host #' + t.host_id,
                    ])}
                  />
                </FormField>
                <code>{chosen.container}</code>
                <FormField label="Errori consecutivi (3–10)">
                  <Input name="failures" inputMode="numeric" defaultValue="3" />
                </FormField>
                <FormField label="Intervallo minimo in minuti (15–1440)">
                  <Input
                    name="cooldown"
                    inputMode="numeric"
                    defaultValue="60"
                  />
                </FormField>
                <FormField label="Canale per l’esito">
                  <Picker
                    name="channel"
                    options={['Pannello', 'Telegram', 'Gotify', 'Webhook'].map(
                      (c) => [c, c],
                    )}
                  />
                </FormField>
                <p>
                  Il riavvio interrompe le connessioni e non è reversibile. Puoi
                  sospendere la regola fino all’invio del comando. Escludi i
                  servizi di accesso amministrativo.
                </p>
                {error && <Alert>{error}</Alert>}
                <div className="plan-row">
                  <Button
                    type="button"
                    disabled={busy}
                    onClick={() => setOpen(false)}
                  >
                    Annulla
                  </Button>
                  <Button disabled={busy} type="submit">
                    Autorizza riavvio
                  </Button>
                </div>
              </form>
            )}
          </DialogContent>
        </Dialog>
      )}
    </section>
  )
}
