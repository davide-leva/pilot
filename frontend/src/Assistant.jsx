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
import { Picker } from './Picker'
import { PlanStatus, usePlanStream } from './PlanStatus'
import { Permissions, usePermissions } from './ConsoleGrant'
import { AssistantMessage } from './AssistantMessage'
import {
  list,
  demo,
  askAssistant,
  session,
  chatList,
  chatHistory,
  sendChat,
} from './api'
import { initial } from './demoConfig'
import { managementKey } from './management'
import { answer, modelContext, snapshot, sensitive, summary } from './assistant'
import './assistant.css'

const mode = demo ? __ASSISTANT__ : 'server'
const sourceName = {
  service_recovery_plan: 'Piano di ripristino',
  service_history: 'Storico del servizio',
  release_history: 'Storico deploy',
  host_console: 'Console host',
  journal_test: 'Test del journal',
  proxy_plan: 'Piano proxy',
  dns_plan: 'Piano DNS',
  deploy_plan: 'Piano deploy',
  stack_plan: 'Rivedi il piano in Operations',
  host_status: 'Host',
  network_status: 'Rete',
  docker_status: 'Docker',
  service_diagnose: 'Servizi',
  certificate_status: 'Certificati',
  project_status: 'Progetti',
  operation_status: 'Operazioni',
  dns_status: 'DNS',
  proxy_status: 'Proxy',
  logs_search: 'Log',
}
const date = (value) =>
  new Date(value).toLocaleString('it-IT', {
    dateStyle: 'short',
    timeStyle: 'short',
  })
const realIdeas = [
  [Server, 'Quali host sono online?'],
  [Network, 'Come stanno i servizi?'],
  [Shuffle, 'Qual è l’ultima release sana di Studio?'],
  [ShieldCheck, 'Quando scadono i certificati?'],
  [Server, 'Quali container hanno aggiornamenti disponibili?'],
]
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
function Reply({ item, view, close, plans, canReview, send, busy }) {
  return (
    <div className="ai-reply">
      <div className="ai-byline">
        <Sparkles />
        Pilot <time>{item.time}</time>
      </div>
      <AssistantMessage text={item.text} />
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
      {item.sources
        ?.filter((s) => s.plan_id)
        .map((s) => (
          <PlanStatus
            key={s.plan_id}
            plan={plans?.find((p) => p.id === s.plan_id)}
            offline={!plans}
            canReview={canReview}
            send={send}
            busy={busy}
          />
        ))}
      {canReview &&
        item.sources
          ?.filter((s) => s.recovery)
          .map((s) => (
            <Button
              key={s.recovery}
              size="sm"
              disabled={busy}
              onClick={() => send('/ripristina ' + s.recovery)}
            >
              Prepara avvio del servizio #{s.recovery}
            </Button>
          ))}
      {item.sources?.map((s, i) => (
        <a
          key={i}
          href={s.link}
          className="ai-source host-link"
          onClick={close}
        >
          {s.stale || s.missing ? <TriangleAlert /> : <ArrowRight />}
          {sourceName[s.tool]}
          {s.console &&
            ` #${s.console.host} · ${s.console.account} · codice ${s.console.exit_code}`}{' '}
          · {date(s.at)}
          {s.stale && ' · Dati obsoleti'}
          {s.missing && ' · Dati assenti'}
          {s.partial && ' · Risultati parziali'}
        </a>
      ))}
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
  const [permission, request] = useState(null)
  const [open, toggle] = useState(false),
    [messages, set] = useState([]),
    [input, type] = useState(''),
    [busy, wait] = useState(false),
    [stats, update] = useState([])
  const [copilot, setCopilot] = useState(false)
  const [provider, configure] = useState(''),
    [threads, remember] = useState([]),
    [current, choose] = useState(''),
    [problem, report] = useState('')
  const access = usePermissions(open, current, choose, report)
  const authorizing = access.waiting
  const observer = access.level === 'observer'
  useEffect(() => {
    if (!open) request(null)
  }, [open, permission])
  useEffect(() => {
    if (demo) return
    let mounted = true
    session()
      .then((s) => {
        if (mounted) {
          configure(s.model || s.assistant || '')
          setCopilot(s.copilot)
        }
      })
      .catch(() => {})
    return () => {
      mounted = false
    }
  }, [])
  useEffect(() => {
    if (!open || demo) return
    let mounted = true
    chatList()
      .then((rows) => {
        if (mounted) remember(rows)
      })
      .catch((e) => {
        if (mounted) report(e.message)
      })
    return () => {
      mounted = false
    }
  }, [open])
  async function restore(id) {
    request(null)
    access.reset()
    if (!id) return clear()
    const seq = ++version.current
    wait(true)
    report('')
    try {
      const rows = await chatHistory(id)
      if (seq !== version.current) return
      choose(id)
      set(
        rows.flatMap((t) => [
          { role: 'user', text: t.question },
          {
            role: 'assistant',
            text: t.answer,
            sources: t.sources,
            time: date(t.created_at),
            note: t.model === 'guided' ? 'Risposta guidata' : t.model,
          },
        ]),
      )
      type('')
    } catch (e) {
      if (seq === version.current) report(e.message)
    } finally {
      if (seq === version.current) wait(false)
    }
  }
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
    request(null)
    access.reset()
    version.current++
    choose('')
    report('')
    set([])
    type('')
    wait(false)
    field.current?.focus()
  }
  async function send(raw, permissionLevel = access.level, view = access.view) {
    const text = raw.trim()
    if (!text || busy || authorizing) return
    request(null)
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
      } else {
        const response = await sendChat(text, current, permissionLevel, view)
        if (id !== version.current) return
        choose(response.conversation_id)
        request(
          response.permission
            ? { ...response.permission, question: text }
            : null,
        )
        remember((prev) =>
          [
            {
              id: response.conversation_id,
              title:
                prev.find((x) => x.id === response.conversation_id)?.title ||
                text.slice(0, 80),
            },
            ...prev.filter((x) => x.id !== response.conversation_id),
          ].slice(0, 50),
        )
        reply = {
          text: response.answer,
          sources: response.sources,
          note:
            response.model === 'guided' ? 'Risposta guidata' : response.model,
        }
      }
    } catch (e) {
      reply = {
        text:
          !demo && e.message
            ? e.message
            : 'Non riesco a consultare i dati adesso. Riprova tra poco.',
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
  const plans = usePlanStream(
    open && messages.some((m) => m.sources?.some((s) => s.plan_id))
      ? current
      : '',
  )
  if (mode === 'off' || (!demo && !provider)) return null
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
          className={demo ? 'ai-drawer' : 'ai-drawer ai-server'}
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
                    : 'Chiedimi di verificare i tuoi servizi.'}
              </DialogDescription>
            </div>
            <Button
              variant="ghost"
              aria-label="Nuova chat"
              title="Nuova chat"
              disabled={!demo && (busy || authorizing)}
              onClick={clear}
            >
              <Plus />
            </Button>
          </div>
          {!demo && (
            <div className="ai-threads">
              <Picker
                aria-label="Conversazione salvata"
                disabled={busy || authorizing}
                value={current}
                onValueChange={restore}
                options={[
                  ['', 'Nuova conversazione'],
                  ...(current && !threads.some((t) => t.id === current)
                    ? [[current, 'Nuova chat']]
                    : []),
                  ...threads.map((t) => [t.id, t.title]),
                ]}
              />
              {problem && <small role="alert">{problem}</small>}
            </div>
          )}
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
                  {demo
                    ? 'Chiedimi come stanno host e servizi o descrivi una modifica alla rete.'
                    : 'Posso verificare lo stato di host, servizi e release. Ogni risposta indica quali dati ho consultato.'}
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
                {(demo ? ideas : realIdeas).map(([Icon, q]) => (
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
                    plans={plans}
                    send={send}
                    busy={busy}
                    canReview={copilot && !observer}
                    close={() => toggle(false)}
                    view={(draft) => {
                      toggle(false)
                      inspect({ ...draft, id: crypto.randomUUID() })
                    }}
                  />
                ),
              )
            )}
            {permission && copilot && (
              <section className="ai-console-request">
                <p>{permission.reason}</p>
                <div className="actions">
                  <Button
                    disabled={busy || authorizing}
                    onClick={() => {
                      const resume = (level, view) =>
                        send(
                          permission.question.startsWith('/')
                            ? permission.question
                            : 'Riprendi il compito precedente con i permessi autorizzati. Verifica lo stato e non ripetere azioni già completate.',
                          level,
                          view,
                        )
                      if (permission.level === 'full') access.ask({ resume })
                      else access.change('copilot', resume)
                    }}
                  >
                    {permission.level === 'full'
                      ? 'Esamina Full Access'
                      : 'Consenti operazioni e continua'}
                  </Button>
                  <Button
                    variant="secondary"
                    disabled={authorizing}
                    onClick={() => request(null)}
                  >
                    Rifiuta
                  </Button>
                </div>
              </section>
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
                disabled={busy || authorizing || !input.trim()}
                aria-label="Invia messaggio"
              >
                <Send />
              </Button>
            </div>
            {!demo ? (
              <Permissions
                access={access}
                model={provider}
                enabled={copilot}
                busy={busy}
                dismiss={() => request(null)}
              />
            ) : (
              <small>Non inserire credenziali.</small>
            )}
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
