import React, { useEffect, useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import { Terminal } from 'lucide-react'
import { agents, consoleAccess } from './api'
import { Picker } from './Picker'

export function ConsoleGrant({
  send,
  onActive,
  conversation,
  provider,
  busy,
  target,
  consumeTarget,
}) {
  const [terminal, inspect] = useState(false)
  const [scope, setScope] = useState('diagnostic')
  const [open, toggle] = useState(false)
  const [hosts, setHosts] = useState([])
  const [host, select] = useState('')
  const [minutes, duration] = useState('1')
  const [grant, show] = useState(null)
  const [error, report] = useState('')
  const [waiting, wait] = useState(false)
  useEffect(() => {
    let live = true,
      timer
    async function poll() {
      try {
        const [active] = await consoleAccess(conversation)
        if (live) show(active || null)
      } catch (e) {
        if (live) report(e.message)
      }
      if (live && grant) timer = setTimeout(poll, 1500)
    }
    if (!waiting) poll()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [conversation, grant?.id, waiting])
  useEffect(() => {
    if (!target) return
    consumeTarget(null)
    setScope('diagnostic')
    setHosts([target])
    select(String(target.host_id))
    duration('1')
    report('')
    toggle(true)
  }, [target, consumeTarget])
  async function review() {
    report('')
    try {
      const list = (await agents()).filter(
        (a) => a.online && a.capabilities.includes('console.assistant.v1'),
      )
      setScope('diagnostic')
      setHosts(list)
      select(String(list[0]?.host_id || ''))
      toggle(true)
    } catch (e) {
      report(e.message)
    }
  }
  useEffect(() => {
    onActive?.(!!grant)
    return () => onActive?.(false)
  }, [grant?.id, onActive])
  const selected = hosts.find((h) => String(h.host_id) === host)
  const tools = (selected?.capabilities || [])
    .filter((x) => /^console\.tool\.(diag|fix)-[a-z][a-z0-9-]{0,30}$/.test(x))
    .map((x) => x.slice(13))
    .filter((x) => scope === 'repair' || x.startsWith('diag-'))
  const journal =
    selected?.journal ??
    selected?.capabilities?.includes('console.journal-test.v1') ??
    false
  async function change(body) {
    wait(true)
    report('')
    try {
      const [active] = await consoleAccess(conversation, body)
      show(active || null)
      toggle(false)
    } catch (e) {
      report(e.message)
    } finally {
      wait(false)
    }
  }
  return (
    <div className="ai-delegate">
      {grant ? (
        <>
          <span role="status">
            Host #{grant.host} · pilot-ai · fino alle{' '}
            {new Date(grant.expires).toLocaleTimeString('it-IT')}
            <br />
            {grant.activity}
            {grant.diagnostic ? ' · Diagnosi' : ' · Intervento'}
          </span>
          <Button size="sm" variant="secondary" onClick={() => inspect(true)}>
            Terminale
          </Button>
          <Dialog open={terminal} onOpenChange={inspect}>
            <DialogContent className="ai-delegate-dialog">
              <DialogTitle>Console host #{grant.host}</DialogTitle>
              <DialogDescription>
                pilot-ai ·{' '}
                {grant.diagnostic ? 'Solo diagnosi' : 'Diagnosi e intervento'} ·
                scade alle {new Date(grant.expires).toLocaleTimeString('it-IT')}
              </DialogDescription>
              <pre className="ai-console-history" role="log">
                {grant.history?.join('\n\n') || 'Sessione pronta'}
                {grant.activity.startsWith('In corso')
                  ? '\n' + grant.activity
                  : ''}
              </pre>
              <div className="actions">
                {[
                  ...grant.commands,
                  ...(grant.journal ? ['journal-test'] : []),
                ].map((cmd) => (
                  <Button
                    key={cmd}
                    size="sm"
                    variant="secondary"
                    disabled={busy || waiting}
                    onClick={() => send('/console ' + cmd)}
                  >
                    {cmd}
                  </Button>
                ))}
              </div>
              <Button
                disabled={waiting}
                onClick={() => change({ revoke: grant.id })}
              >
                Revoca sessione
              </Button>
            </DialogContent>
          </Dialog>
          <Button
            size="sm"
            variant="secondary"
            disabled={waiting}
            onClick={() => change({ revoke: grant.id })}
          >
            Revoca
          </Button>
        </>
      ) : (
        <Button
          size="sm"
          variant="ghost"
          disabled={busy || waiting}
          onClick={review}
        >
          <Terminal />
          Console host
        </Button>
      )}
      {error && !open && <small role="alert">{error}</small>}
      <Dialog open={open} onOpenChange={toggle}>
        <DialogContent className="ai-delegate-dialog">
          <DialogTitle>Delega Console host</DialogTitle>
          <DialogDescription>
            Scegli cosa può fare {provider} in questa conversazione con
            l’account Linux pilot-ai.
          </DialogDescription>
          {host ? (
            <>
              <Picker
                aria-label="Host della delega"
                value={host}
                onValueChange={select}
                options={hosts.map((h) => [
                  String(h.host_id),
                  h.hostname + ' · #' + h.host_id,
                ])}
              />
              <Picker
                aria-label="Durata della delega"
                value={minutes}
                onValueChange={duration}
                options={[
                  ['1', '1 minuto'],
                  ['5', '5 minuti'],
                ]}
              />
              <Picker
                aria-label="Permessi della sessione"
                value={scope}
                onValueChange={setScope}
                options={[
                  ['diagnostic', 'Solo diagnosi'],
                  ['repair', 'Diagnosi e intervento'],
                ]}
              />
              <p>
                {scope === 'repair'
                  ? 'Pilot può ripristinare il servizio senza ulteriori conferme. Il comando recover verifica prima il guasto e poi il risultato.'
                  : 'Pilot può controllare lo stato e verificare la disponibilità. Le riparazioni e la scrittura nel journal sono escluse.'}{' '}
                Riceve i codici di uscita e le misure numeriche degli strumenti
                autorizzati.{' '}
                {tools.length > 0 && (
                  <>
                    Strumenti aggiuntivi inclusi nella delega{' '}
                    <strong>{tools.join(', ')}</strong>.{' '}
                  </>
                )}{' '}
                La revoca interrompe la sessione e conserva le modifiche già
                applicate.
              </p>
              {journal && scope === 'repair' && (
                <p>
                  La sessione consente anche di scrivere e rileggere un
                  messaggio di prova nel journal con il tag{' '}
                  <code>pilot-test</code> tramite{' '}
                  <code>/console journal-test</code>.
                </p>
              )}
              <Button
                disabled={waiting || busy}
                onClick={() =>
                  change({
                    host: Number(host),
                    minutes: Number(minutes),
                    diagnostic: scope === 'diagnostic',
                    journal: scope === 'repair' && journal,
                    tools,
                  })
                }
              >
                Autorizza sessione
              </Button>
            </>
          ) : (
            <p>Nessun host online con terminale dedicato abilitato.</p>
          )}
          {error && <small role="alert">{error}</small>}
        </DialogContent>
      </Dialog>
    </div>
  )
}
