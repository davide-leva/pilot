import React, { useEffect, useRef, useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import { TriangleAlert, Terminal } from 'lucide-react'
import { Picker } from './Picker'
import { consoleAccess } from './api'

export function usePermissions(open, current, choose, report) {
  const [level, setLevel] = useState('observer'),
    [pending, ask] = useState(null),
    [waiting, wait] = useState(false),
    [history, show] = useState([])
  const active = useRef(null),
    generation = useRef(0)
  function release() {
    generation.current++
    const grant = active.current
    active.current = null
    if (grant)
      consoleAccess(
        grant.conversation_id,
        { revoke: grant.id },
        grant.view,
      ).catch(() => {})
  }
  function reset() {
    release()
    setLevel('observer')
    ask(null)
    wait(false)
    show([])
  }
  useEffect(() => {
    if (!open) {
      reset()
      return
    }
    window.addEventListener('pagehide', reset)
    return () => {
      window.removeEventListener('pagehide', reset)
      release()
    }
  }, [open])
  useEffect(() => {
    const grant = active.current
    if (level !== 'full' || !grant) return
    let timer
    async function poll() {
      try {
        const result = await consoleAccess(
          grant.conversation_id,
          { renew: grant.id },
          grant.view,
        )
        if (active.current !== grant) return
        show(result.history || [])
      } catch (e) {
        if (active.current === grant) {
          reset()
          report('Full Access interrotto. ' + e.message)
        }
        return
      }
      timer = setTimeout(poll, 3000)
    }
    timer = setTimeout(poll, 1500)
    return () => clearTimeout(timer)
  }, [level])
  async function change(next, resume) {
    if (waiting) return
    release()
    ask(null)
    show([])
    report('')
    if (next !== 'full') {
      setLevel(next)
      resume?.(next, '')
      return
    }
    const seq = generation.current
    const view = Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) =>
      n.toString(16).padStart(2, '0'),
    ).join('')
    wait(true)
    try {
      const grant = await consoleAccess(current || 'new', { full: true }, view)
      if (seq !== generation.current) {
        await consoleAccess(grant.conversation_id, { revoke: grant.id }, view)
        return
      }
      active.current = { ...grant, view }
      choose(grant.conversation_id)
      setLevel('full')
      resume?.('full', view)
    } catch (e) {
      if (seq === generation.current) report(e.message)
    } finally {
      if (seq === generation.current) wait(false)
    }
  }
  return {
    level,
    view: active.current?.view,
    waiting,
    pending,
    ask,
    change,
    reset,
    history,
  }
}

export function Permissions({ access, model, enabled, busy, dismiss }) {
  const { level, waiting, pending, ask, change, history } = access
  const [terminal, inspect] = useState(false)
  return (
    <footer className="ai-permissions">
      <span title={model}>{model}</span>
      {level === 'full' && (
        <Button
          type="button"
          aria-label="Registro console"
          variant="ghost"
          size="sm"
          onClick={() => inspect(true)}
        >
          <Terminal size={15} />
        </Button>
      )}
      {level === 'full' && (
        <TriangleAlert
          aria-label="Accesso completo a tutti gli host"
          size={16}
        />
      )}
      <Picker
        aria-label="Permesso della chat"
        value={level}
        disabled={!enabled || waiting || (busy && level !== 'full')}
        onValueChange={(v) => {
          if (v === level) return
          dismiss()
          if (v === 'full') ask({})
          else change(v)
        }}
        options={[
          ['observer', 'Lettura'],
          ['copilot', 'Operazioni'],
          ['full', '⚠ Full Access'],
        ]}
      />
      {level === 'full' && (
        <Button
          type="button"
          variant="secondary"
          size="sm"
          onClick={() => change('observer')}
        >
          Revoca
        </Button>
      )}
      {pending && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!v) ask(null)
          }}
        >
          <DialogContent className="ai-delegate-dialog">
            <DialogTitle>
              <TriangleAlert /> Full Access su tutti gli host
            </DialogTitle>
            <DialogDescription>
              Per tutta questa chat l’agente potrà eseguire comandi shell su
              qualsiasi host abilitato, anche se si collega in seguito. Potrà
              modificare o cancellare dati senza altre conferme, con i privilegi
              dell’account configurato su ciascun host.
            </DialogDescription>
            <p>
              Il modello {model} riceverà l’output dei comandi, che può
              includere dati sensibili. Chiudendo o cambiando chat revochi
              l’accesso. Le modifiche già applicate restano.
            </p>
            <div className="actions">
              <Button
                type="button"
                variant="secondary"
                onClick={() => ask(null)}
              >
                Annulla
              </Button>
              <Button
                type="button"
                onClick={() => change('full', pending.resume)}
              >
                Autorizza Full Access
              </Button>
            </div>
          </DialogContent>
        </Dialog>
      )}
      {terminal && level === 'full' && (
        <Dialog open onOpenChange={inspect}>
          <DialogContent className="ai-delegate-dialog">
            <DialogTitle>Console · tutti gli host</DialogTitle>
            <DialogDescription>
              Ultimi comandi e risultati della chat.
            </DialogDescription>
            <pre className="ai-console-history" role="log">
              {history.join('\n\n') || 'Nessun comando eseguito.'}
            </pre>
            <Button
              type="button"
              onClick={() => {
                inspect(false)
                change('observer')
              }}
            >
              Revoca Full Access
            </Button>
          </DialogContent>
        </Dialog>
      )}
    </footer>
  )
}
