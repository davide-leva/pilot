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
  onActive,
  conversation,
  provider,
  busy,
  target,
  consumeTarget,
}) {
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
            {grant.history?.length > 0 && (
              <details>
                <summary>Attività della sessione</summary>
                <pre>{grant.history.join('\n')}</pre>
              </details>
            )}
          </span>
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
            Autorizza {provider} in questa conversazione a diagnosticare e
            ripristinare il servizio locale tramite l’account Linux pilot-ai.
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
              <p>
                Il terminale può eseguire direttamente status, repair e verify
                senza ulteriori conferme. Riceve i codici di uscita e le misure
                numeriche degli strumenti autorizzati.{' '}
                {tools.length > 0 && (
                  <>
                    Strumenti aggiuntivi inclusi nella delega{' '}
                    <strong>{tools.join(', ')}</strong>.{' '}
                  </>
                )}{' '}
                La revoca interrompe la sessione e conserva le modifiche già
                applicate.
              </p>
              {journal && (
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
                    journal,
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
