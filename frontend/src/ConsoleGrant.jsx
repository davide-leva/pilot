import { createPortal } from 'react-dom'
import React, { useEffect, useState, useRef } from 'react'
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
  view,
  slot,
  onActive,
  onWaiting,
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
  const live = useRef(false),
    activeID = useRef('')
  const [grant, show] = useState(null)
  const [error, report] = useState('')
  const [waiting, wait] = useState(false)
  useEffect(() => {
    live.current = true
    function release() {
      live.current = false
      if (activeID.current) {
        consoleAccess(conversation, { revoke: activeID.current }, view).catch(
          () => {},
        )
        activeID.current = ''
      }
    }
    function hide() {
      release()
      show(null)
      consumeTarget(null)
    }
    function restore() {
      live.current = true
    }
    window.addEventListener('pagehide', hide)
    window.addEventListener('pageshow', restore)
    return () => {
      window.removeEventListener('pagehide', hide)
      window.removeEventListener('pageshow', restore)
      release()
    }
  }, [conversation, view, consumeTarget])
  useEffect(() => {
    if (!grant || waiting) return
    let cancelled = false,
      timer
    async function poll() {
      try {
        const [active] = await consoleAccess(
          conversation,
          { renew: grant.id },
          view,
        )
        if (cancelled || !live.current) return
        show(active)
        report('')
      } catch (e) {
        if (cancelled || !live.current) return
        report(e.message)
        if (e.message === 'Sessione terminata') {
          activeID.current = ''
          show(null)
          return
        }
      }
      timer = setTimeout(poll, terminal ? 1500 : 10000)
    }
    timer = setTimeout(poll, terminal ? 500 : 10000)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [conversation, view, grant?.id, waiting, terminal])
  useEffect(() => {
    if (!target) return
    setScope(target.scope || 'diagnostic')
    setHosts([target])
    select(String(target.host_id))
    report('')
    const frame = requestAnimationFrame(() =>
      slot?.scrollIntoView({ block: 'end' }),
    )
    return () => cancelAnimationFrame(frame)
  }, [target, slot])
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
  useEffect(() => {
    onWaiting(waiting)
    return () => onWaiting(false)
  }, [waiting, onWaiting])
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
    if (waiting) return
    wait(true)
    report('')
    try {
      const [active] = await consoleAccess(conversation, body, view)
      if (!live.current) {
        if (active)
          await consoleAccess(conversation, { revoke: active.id }, view)
        return
      }
      activeID.current = active?.id || ''
      consumeTarget(null)
      if (active && target?.scope)
        send(
          'Ho autorizzato la console per questa chat. Riprendi il compito precedente, verifica lo stato e non ripetere operazioni già eseguite.',
        )
      show(active || null)
      toggle(false)
    } catch (e) {
      report(e.message)
    } finally {
      wait(false)
    }
  }
  const form = (
    <>
      <p>
        La delega termina se chiudi o cambi chat. Puoi revocarla in qualsiasi
        momento.
      </p>
      {host ? (
        <>
          {!target && (
            <Picker
              disabled={waiting}
              aria-label="Host della delega"
              value={host}
              onValueChange={(v) => {
                select(v)
                setScope('diagnostic')
              }}
              options={hosts.map((h) => [
                String(h.host_id),
                h.hostname + ' · #' + h.host_id,
              ])}
            />
          )}
          <Picker
            disabled={waiting}
            aria-label="Permessi della sessione"
            value={scope}
            onValueChange={setScope}
            options={[
              ['diagnostic', 'Solo diagnosi'],
              ['repair', 'Diagnosi e intervento'],
              ...(journal ? [['journal', 'Diagnosi e test journal']] : []),
            ]}
          />
          <p>
            {scope === 'repair'
              ? 'Pilot può ripristinare il servizio senza ulteriori conferme. Il comando recover verifica prima il guasto e poi il risultato.'
              : scope === 'journal'
                ? 'Pilot può eseguire controlli e una prova del journal. Le riparazioni sono escluse.'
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
          {journal && (scope === 'repair' || scope === 'journal') && (
            <p>
              La sessione consente anche di scrivere e rileggere un messaggio di
              prova nel journal con il tag <code>pilot-test</code> tramite{' '}
              <code>/console journal-test</code>.
            </p>
          )}
          <Button
            disabled={waiting || busy}
            onClick={() =>
              change({
                host: Number(host),
                until_close: true,
                diagnostic: scope !== 'repair',
                journal: scope !== 'diagnostic' && journal,
                tools,
              })
            }
          >
            {target?.scope
              ? 'Autorizza e continua'
              : 'Autorizza per questa chat'}
          </Button>
        </>
      ) : (
        <p>Nessun host online con terminale dedicato abilitato.</p>
      )}
    </>
  )
  return (
    <div className="ai-delegate">
      {grant ? (
        <>
          <span role="status">
            Host #{grant.host} · pilot-ai · fino alla chiusura della chat
            <br />
            {grant.activity}
            {grant.diagnostic
              ? grant.journal
                ? ' · Diagnosi e test journal'
                : ' · Diagnosi'
              : ' · Intervento'}
          </span>
          <Button size="sm" variant="secondary" onClick={() => inspect(true)}>
            Terminale
          </Button>
          <Dialog open={terminal} onOpenChange={inspect}>
            <DialogContent className="ai-delegate-dialog">
              <DialogTitle>Console host #{grant.host}</DialogTitle>
              <DialogDescription>
                pilot-ai ·{' '}
                {grant.diagnostic
                  ? grant.journal
                    ? 'Diagnosi e test journal'
                    : 'Solo diagnosi'
                  : 'Diagnosi e intervento'}{' '}
                · fino alla chiusura della chat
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
      ) : target ? (
        slot &&
        String(target.host_id) === host &&
        createPortal(
          <section
            className="ai-console-request"
            aria-label="Richiesta di accesso alla console"
          >
            <strong>
              <Terminal size={16} /> {target.hostname} · #{target.host_id}
            </strong>
            <small>{provider} · account pilot-ai</small>
            {target.reason && <p>{target.reason}</p>}
            {form}
            <Button
              size="sm"
              variant="secondary"
              disabled={waiting}
              onClick={() => {
                consumeTarget(null)
                report('')
              }}
            >
              Rifiuta
            </Button>
            {error && <small role="alert">{error}</small>}
          </section>,
          slot,
        )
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
      {error && !target && !open && <small role="alert">{error}</small>}
      <Dialog open={open} onOpenChange={toggle}>
        <DialogContent className="ai-delegate-dialog">
          <DialogTitle>Delega Console host</DialogTitle>
          <DialogDescription>
            Scegli cosa può fare {provider} in questa conversazione con
            l’account Linux pilot-ai.
          </DialogDescription>
          {form}
          {error && <small role="alert">{error}</small>}
        </DialogContent>
      </Dialog>
    </div>
  )
}
