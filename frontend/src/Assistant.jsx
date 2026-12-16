import React, { useEffect, useRef, useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import {
  Sparkles,
  Send,
  Network,
  Shuffle,
  ShieldCheck,
  ArrowRight,
  Plus,
  Server,
  TriangleAlert,
} from 'lucide-react'
import { list, demo, askAssistant } from './api'
import { initial } from './demoConfig'
import { managementKey } from './management'
import { answer, modelContext, snapshot, sensitive, summary } from './assistant'
import './assistant.css'

const mode = __ASSISTANT__
const ideas = [
  [Network, 'Come sta la rete?'],
  [Server, 'Quali servizi sono offline?'],
  [ShieldCheck, 'Chi usa la rete di Gluetun?'],
  [Shuffle, 'Proponi una modifica per i servizi offline'],
  [Shuffle, 'Proponi uno stream TCP da 10.0.30.101:2222 a 10.0.5.102:2222'],
]
async function read() {
  const [hosts, nodes, interfaces, apps, records, routes, certs, ingress] =
    await Promise.all(
      [
        'docker',
        'network',
        'interfaces',
        'services',
        'records',
        'routes',
        'certs',
        'ingress',
      ].map(list),
    )
  const rules =
    JSON.parse(localStorage.getItem(managementKey))?.rules || initial.rules
  const manual = JSON.parse(localStorage.getItem('pilot.demo.subnets.v1')) || []
  return snapshot({
    hosts,
    nodes,
    interfaces,
    apps,
    rules,
    manual,
    resources: { records, routes, certs, ingress },
  })
}
function Reply({ item, view, close }) {
  return (
    <div className="ai-reply">
      <div className="ai-byline">
        <Sparkles />
        Pilot <time>{item.time}</time>
      </div>
      <div className="ai-text">{item.text}</div>
      {item.rows?.length > 0 && (
        <div className="ai-data">
          {(item.draft || item.blocked) && (
            <strong>
              {item.blocked ? <TriangleAlert /> : <Shuffle />}
              {item.blocked ? 'Conflitto rilevato' : 'Proposta da verificare'}
            </strong>
          )}
          {item.rows.map(([label, value], i) => (
            <div key={i}>
              <span>{label}</span>
              <b>{value}</b>
            </div>
          ))}
        </div>
      )}
      {item.note && <small>{item.note}</small>}
      {item.draft ? (
        <Button onClick={() => view(item.draft)}>
          Rivedi nell’editor <ArrowRight />
        </Button>
      ) : (
        item.link && (
          <a href={item.link[1]} className="host-link" onClick={close}>
            {item.link[0]} <ArrowRight />
          </a>
        )
      )}
    </div>
  )
}
export function Assistant({ inspect }) {
  const [open, toggle] = useState(false),
    [messages, set] = useState([]),
    [input, type] = useState(''),
    [busy, wait] = useState(false),
    [stats, update] = useState([])
  const field = useRef(null),
    log = useRef(null),
    version = useRef(0)
  useEffect(() => {
    if (!open || !demo) return
    let active = true
    read()
      .then((s) => {
        if (active) update(summary(s).labels)
      })
      .catch(() => {
        if (active) update([])
      })
    return () => {
      active = false
    }
  }, [open])
  useEffect(() => {
    if (open && log.current) log.current.scrollTop = log.current.scrollHeight
  }, [messages, open, busy])
  function clear() {
    version.current++
    set([])
    type('')
    wait(false)
    field.current?.focus()
  }
  async function send(raw) {
    const text = raw.trim()
    if (!text || busy) return
    const id = ++version.current
    const blocked = sensitive(text)
    const question = {
      role: 'user',
      text: blocked ? '[Messaggio nascosto per sicurezza]' : text,
    }
    const history = messages
      .slice(-6)
      .map((m) => ({ role: m.role, content: m.text }))
    set((old) => [...old.slice(-78), question])
    type('')
    wait(true)
    let reply
    try {
      if (blocked)
        reply = {
          text: 'Il messaggio sembra contenere credenziali. Non è stato inviato al modello. Riprova senza inserire valori riservati.',
        }
      else if (demo) {
        const s = await read()
        reply = answer(text, s, messages.at(-1))
        if (
          mode === 'local' &&
          !reply.draft &&
          !reply.blocked &&
          !/secret|password|token|credenzial/i.test(text)
        ) {
          try {
            const response = await askAssistant(text, history, modelContext(s))
            reply = {
              ...reply,
              text: response,
              note: 'Risposta del modello locale · Verifica i dati prima di intervenire.',
            }
          } catch {
            reply.note = 'Modello non disponibile. Risposta della demo locale.'
          }
        }
      } else reply = { text: await askAssistant(text, history) }
    } catch {
      reply = {
        text: 'Non riesco a consultare i dati adesso. Riprova tra poco.',
      }
    }
    if (id !== version.current) return
    set((old) => [
      ...old,
      {
        ...reply,
        role: 'assistant',
        time: new Date().toLocaleTimeString('it', {
          hour: '2-digit',
          minute: '2-digit',
        }),
      },
    ])
    wait(false)
    field.current?.focus()
  }
  if (mode === 'off') return null
  return (
    <>
      <Button
        className="ai-launch"
        variant="secondary"
        aria-label="Assistente AI"
        title="Assistente AI"
        onClick={() => toggle(true)}
      >
        <Sparkles />
        <span>AI</span>
      </Button>
      <Dialog open={open} onOpenChange={toggle}>
        <DialogContent
          className="ai-drawer"
          onOpenAutoFocus={(e) => {
            e.preventDefault()
            field.current?.focus()
            if (log.current) log.current.scrollTop = log.current.scrollHeight
          }}
        >
          <div className="ai-top">
            <span className="ai-mark">
              <Sparkles />
            </span>
            <div>
              <DialogTitle>Assistente Pilot</DialogTitle>
              <DialogDescription>
                {mode === 'demo'
                  ? 'Demo locale · Risposte guidate'
                  : mode === 'local'
                    ? 'Ollama locale · Dati di prova'
                    : 'AI · Solo consultazione'}
              </DialogDescription>
            </div>
            <Button
              variant="ghost"
              aria-label="Nuova chat"
              title="Nuova chat"
              onClick={clear}
            >
              <Plus />
            </Button>
          </div>
          <div
            className="ai-log"
            role="log"
            ref={log}
            aria-label="Conversazione"
            aria-live="polite"
          >
            {!messages.length ? (
              <div className="ai-intro">
                <h3>Cosa vuoi controllare?</h3>
                <p>
                  Chiedimi come stanno host e servizi o descrivi una modifica
                  alla rete.
                </p>
                {stats.length > 0 && (
                  <div className="ai-stats">
                    {stats.map(([label, value]) => (
                      <div key={label}>
                        <b>{value}</b>
                        <span>{label}</span>
                      </div>
                    ))}
                  </div>
                )}
                <h4>Prova a chiedere</h4>
                {ideas.map(([Icon, q]) => (
                  <button key={q} className="ai-idea" onClick={() => send(q)}>
                    <Icon />
                    <span>{q}</span>
                    <ArrowRight />
                  </button>
                ))}
              </div>
            ) : (
              messages.map((m, i) =>
                m.role === 'user' ? (
                  <div className="ai-user" key={i}>
                    {m.text}
                  </div>
                ) : (
                  <Reply
                    key={i}
                    item={m}
                    close={() => toggle(false)}
                    view={(draft) => {
                      toggle(false)
                      inspect({ ...draft, id: crypto.randomUUID() })
                    }}
                  />
                ),
              )
            )}
            {busy && (
              <div role="status" className="ai-byline">
                <Sparkles />
                Consulto i dati…
              </div>
            )}
          </div>
          <form
            className="ai-compose"
            onSubmit={(e) => {
              e.preventDefault()
              send(input)
            }}
          >
            <div>
              <textarea
                maxLength={1600}
                ref={field}
                rows={2}
                placeholder="Scrivi un messaggio…"
                aria-label="Messaggio"
                value={input}
                onChange={(e) => type(e.target.value)}
                onKeyDown={(e) => {
                  if (
                    e.key === 'Enter' &&
                    !e.shiftKey &&
                    !e.nativeEvent.isComposing
                  ) {
                    e.preventDefault()
                    send(input)
                  }
                }}
              />
              <Button
                type="submit"
                disabled={busy || !input.trim()}
                aria-label="Invia messaggio"
              >
                <Send />
              </Button>
            </div>
            <small>
              Non inserire credenziali. La chat non applica modifiche.
            </small>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
