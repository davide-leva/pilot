import { tr, locale } from './i18n.ts'
import React, { useEffect, useRef, useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import {
  Activity,
  ChevronDown,
  Cpu,
  Coins,
  RotateCcw,
  Wrench,
  Sparkles,
  Send,
  Network,
  Shuffle,
  ShieldCheck,
  ShieldAlert,
  ArrowRight,
  Plus,
  PanelLeft,
  Server,
  TriangleAlert,
} from 'lucide-react'
import { ChatText, selectedMentions, useChatCommands } from './ChatCommands'
import { PilotBot } from './PilotBot'
import { ConversationHistory } from './ConversationHistory'
import { PlanStatus, usePlanStream } from './PlanStatus'
import {
  AgentConsole,
  Permissions,
  usePermissions,
  rememberMode,
} from './ConsoleGrant'
import { AssistantMessage } from './AssistantMessage'
import {
  session,
  chatList,
  archiveChat,
  deleteChat,
  chatTask,
  streamChatTask,
  chatHistory,
  sendChat,
} from './api'
import { sensitive } from './assistant'
import { AssistantProgress, ActionTimeline } from './AssistantProgress'
import './assistant.css'
const sourceName = {
  page_title: tr('Conversation title'),
  agent_status: 'Agent',
  host_system: tr('Operating system'),
  host_capacity: tr('Memory and disk'),
  host_history: tr('Performance history'),
  network_interfaces: tr('Interfaces and traffic'),
  docker_environments: tr('Docker environments'),
  docker_stacks: 'Stack Compose',
  docker_health: tr('Container health'),
  docker_metrics: tr('Container resource usage'),
  docker_mounts: tr('Mounted volumes'),
  docker_networks: tr('Docker networks'),
  docker_ports: tr('Container ports'),
  docker_updates: tr('Image updates'),
  service_create: tr('Creating the Pilot service'),
  service_catalog: tr('Service catalog'),
  service_target: tr('Service target'),
  service_monitor: tr('Monitoring and maintenance'),
  service_availability: tr('Service availability'),
  service_events: tr('Service alerts'),
  provider_health: tr('Provider status'),
  dns_records: tr('DNS records'),
  proxy_routes: 'Proxy',
  proxy_paths: tr('Proxy paths'),
  proxy_redirects: 'Redirect',
  proxy_streams: 'Stream',
  certificate_inventory: tr('Certificate inventory'),
  build_history: tr('Build history'),
  push_history: tr('Push history'),
  webhook_status: tr('Project webhook'),
  secret_inventory: tr('Secret metadata'),
  secret_usage: tr('Secret usage'),
  secret_history: tr('Secret history'),
  service_check: tr('Real-time verification'),
  port_lookup: tr('Port check'),
  gitea_repositories: 'Repository Gitea',
  gitea_branches: tr('Gitea branches'),
  pilot_validate: tr('Check .pilot'),
  proxy_create_plan: tr('Proxy creation'),
  path_create_plan: tr('Route creation'),
  redirect_create_plan: tr('Redirect creation'),
  stream_create_plan: tr('Stream creation'),
  certificate_issue_plan: tr('Certificate issuance'),
  certificate_renew_plan: tr('Certificate renewal'),
  dns_delete_plan: tr('DNS record deletion'),
  proxy_delete_plan: tr('Proxy deletion'),
  path_delete_plan: tr('Path deletion'),
  redirect_delete_plan: tr('Delete redirect'),
  stream_delete_plan: tr('Stream removal'),
  host_check_plan: tr('Updating inventory'),
  service_recovery_plan: tr('Recovery plan'),
  service_history: tr('Service history'),
  release_history: tr('Deployment history'),
  host_console: tr('Host Console'),
  journal_test: tr('Journal Test'),
  proxy_plan: tr('Proxy Plan'),
  dns_plan: tr('DNS Plan'),
  dns_create_plan: tr('DNS record creation'),
  deploy_plan: tr('Deployment plan [proposal]'),
  stack_plan: 'Docker',
  host_status: 'Host',
  network_status: tr('Network'),
  docker_status: 'Docker',
  service_diagnose: tr('Services'),
  certificate_status: tr('Certificates'),
  project_status: tr('Projects'),
  project_config: tr('Project configuration'),
  project_services: tr('Project services'),
  operation_status: tr('Operations'),
  dns_status: 'DNS',
  proxy_status: 'Proxy',
  logs_search: tr('Log'),
}
const date = (value) =>
  new Date(value).toLocaleString(locale, {
    dateStyle: 'short',
    timeStyle: 'short',
  })
const ideas = [
  [Server, tr('Which hosts are online?')],
  [Network, tr('How are the services running?')],
  [Shuffle, tr('What is Studio’s latest healthy release?')],
  [ShieldCheck, tr('When do certificates expire?')],
  [Server, tr('Which containers have updates available?')],
] as const
function ResponseAnalysis({ item, access, close }) {
  const sources = item.sources?.filter((s) => !s.plan_id) || []
  const usage = item.usage
  if (!item.note && !sources.length && !usage) return null
  const warning = sources.some((s) => s.stale || s.missing || s.partial)
  return (
    <details className="ai-analysis">
      <summary>
        <Activity />
        {tr('Response analysis')}
        {warning && (
          <span className="ai-caution">
            <TriangleAlert /> {tr('Incomplete data')}
          </span>
        )}
        <ChevronDown />
      </summary>
      <div>
        {item.note && (
          <strong>
            <Cpu />
            {item.note}
          </strong>
        )}
        {usage && (
          <div className="ai-usage">
            <span>
              <Wrench />
              {tr('{count} operations', { count: usage.calls })}
            </span>
            {usage.retries > 0 && (
              <span>
                <RotateCcw />
                {usage.retries}{' '}
                {usage.retries === 1 ? tr('recovery') : tr('recoveries')}
              </span>
            )}
            {usage.tokens > 0 && (
              <span>
                <Activity />
                {usage.tokens.toLocaleString(locale)} token
              </span>
            )}
            {usage.microcents > 0 && (
              <span>
                <Coins />≈{' '}
                {(usage.microcents / 1000000).toLocaleString(locale, {
                  maximumSignificantDigits: 3,
                })}{' '}
                cent.
              </span>
            )}
          </div>
        )}
        {usage?.actions?.length > 0 && (
          <ActionTimeline
            actions={usage.actions}
            labels={sourceName}
            since={usage.started_at}
          />
        )}
        {sources.length > 0 && (
          <b>
            {tr('Sources ·')} {sources.length}
          </b>
        )}
        {sources.map((s, i) => {
          if (s.console) {
            const session = access.sessions.find(
              (x) => String(x.host) === s.console.host,
            )
            const label = `${tr('Console #')}${s.console.host} · ${s.console.account} ${tr('· code')} ${s.console.exit_code}`
            return session ? (
              <button
                key={i}
                className="ai-source host-link"
                onClick={() => {
                  access.select(session.id)
                  access.inspect(true)
                }}
              >
                <ArrowRight />
                {label} {tr('· Open console')}
              </button>
            ) : (
              <small key={i}>
                {label} · {date(s.at)}
              </small>
            )
          }
          return (
            <a
              key={i}
              href={s.link}
              className="ai-source host-link"
              onClick={close}
            >
              {s.stale || s.missing ? <TriangleAlert /> : <ArrowRight />}
              {sourceName[s.tool]} · {date(s.at)}
              {s.stale && ' ' + tr('· Stale data')}
              {s.missing && ' ' + tr('· Not available data')}
              {s.partial && ' ' + tr('· Partial results')}
            </a>
          )
        })}
      </div>
    </details>
  )
}
function Reply({ item, close, plans, canReview, send, busy, access }) {
  return (
    <div className="ai-reply">
      <div className="ai-byline">
        <Sparkles />
        Pilot <time>{item.time}</time>
      </div>
      <AssistantMessage text={item.text} />
      {item.rows?.length > 0 && (
        <div className="ai-data">
          {item.blocked && (
            <strong>
              {item.blocked ? <TriangleAlert /> : <Shuffle />}
              {item.blocked ? tr('Conflict detected') : tr('Proposed to check')}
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
            automatic={s.automatic}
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
              onClick={() => send('/recover ' + s.recovery)}
            >
              {tr('Prepare to start service #')}
              {s.recovery}
            </Button>
          ))}
      {item.link && (
        <a href={item.link[1]} className="host-link" onClick={close}>
          {item.link[0]} <ArrowRight />
        </a>
      )}
      <ResponseAnalysis item={item} access={access} close={close} />
    </div>
  )
}
export function Assistant() {
  const [permission, request] = useState(null)
  const [open, toggle] = useState(false),
    [messages, set] = useState([]),
    [input, type] = useState(''),
    [busy, wait] = useState(false)
  const [task, setTask] = useState(
    () => sessionStorage.getItem('pilot.ai.task') || '',
  )
  const [progress, setProgress] = useState(null)
  const [expanded, expand] = useState(false)
  const [copilot, setCopilot] = useState(false)
  const [provider, configure] = useState(''),
    [threads, remember] = useState([]),
    [current, choose] = useState(''),
    [problem, report] = useState('')
  const access = usePermissions(open, current, choose, report, copilot, busy)
  const [sidebar, showSidebar] = useState(false)
  const [changing, setChanging] = useState(false)
  const title =
    progress?.title ||
    threads.find((t) => t.id === current)?.title ||
    (current ? tr('New chat') : tr('Pilot assistant'))
  const terminal = access.panel && access.level === 'full'
  async function change(thread, archived) {
    setChanging(true)
    report('')
    try {
      if (archived === null) await deleteChat(thread.id)
      else await archiveChat(thread.id, archived)
      remember((rows) =>
        archived === null
          ? rows.filter((t) => t.id !== thread.id)
          : rows.map((t) => (t.id === thread.id ? { ...t, archived } : t)),
      )
      if (archived === null) rememberMode(thread.id, 'observer')
      if (current === thread.id) clear()
    } catch (e) {
      showSidebar(false)
      report(e.message)
    } finally {
      setChanging(false)
    }
  }
  const authorizing = access.waiting
  const observer = access.level === 'observer'
  useEffect(() => {
    if (!open) {
      request(null)
      showSidebar(false)
    }
  }, [open, permission])
  useEffect(() => {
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
    if (!open || changing) return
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
  }, [open, changing])
  async function restore(id) {
    request(null)
    if (!id) return clear()
    const seq = ++version.current
    wait(true)
    report('')
    try {
      const rows = await chatHistory(id)
      if (seq !== version.current) return
      access.reset()
      choose(id)
      set(
        rows.flatMap((t) => [
          {
            role: 'user',
            text: t.question,
          },
          {
            role: 'assistant',
            text: t.answer,
            sources: t.sources,
            usage: t.usage,
            time: date(t.created_at),
            note: t.model === 'guided' ? tr('Guided response') : t.model,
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
  const follow = useRef(true)
  useEffect(() => {
    follow.current = true
  }, [open, current])
  useEffect(() => {
    if (open && log.current && follow.current)
      log.current.scrollTop = log.current.scrollHeight
  }, [messages, open, busy, progress?.partial])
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
  function rememberTitle(response, text = '') {
    remember((prev) => [
      {
        id: response.conversation_id,
        updated_at: new Date().toISOString(),
        title:
          response.title ||
          prev.find((x) => x.id === response.conversation_id)?.title ||
          text.slice(0, 80) ||
          tr('AI intervention'),
      },
      ...prev.filter((x) => x.id !== response.conversation_id),
    ])
  }
  function accept(response, text) {
    access.bind(response.conversation_id)
    choose(response.conversation_id)
    request(
      response.permission
        ? {
            ...response.permission,
            question: text,
          }
        : null,
    )
    rememberTitle(response, text)
    return {
      text: response.answer,
      sources: response.sources,
      note:
        response.model === 'guided' ? tr('Guided response') : response.model,
    }
  }
  useEffect(() => {
    if (!task) return
    let active = true,
      timer
    wait(true)
    const controller = new AbortController()
    let streaming = true
    async function poll() {
      try {
        const result = streaming
          ? await streamChatTask(
              task,
              (status) => {
                if (active) setProgress(status)
              },
              controller.signal,
            )
          : await chatTask(task)
        streaming = false
        if (!active) return
        if (!result.done) {
          setProgress(result)
          timer = setTimeout(poll, 900)
          return
        }
        if (result.error) throw Error(result.error)
        if (!messages.length) {
          rememberTitle(result.reply)
          await restore(result.reply.conversation_id)
        } else {
          const reply = accept(result.reply, messages.at(-1)?.text || '')
          set((old) => [
            ...old,
            {
              ...reply,
              role: 'assistant',
              usage: {
                actions: result.actions,
                started_at: result.started_at,
                calls: result.calls,
                retries: result.retries,
                tokens: result.tokens,
                microcents: result.microcents,
              },
              time: new Date().toLocaleTimeString(locale),
            },
          ])
        }
      } catch (e) {
        if (!active) return
        if (e instanceof TypeError || e.name === 'TimeoutError') {
          streaming = false
          timer = setTimeout(poll, 1000)
          return
        }
        report(e.message)
      }
      if (!active) return
      sessionStorage.removeItem('pilot.ai.task')
      expand(false)
      setProgress(null)
      setTask('')
      wait(false)
    }
    poll()
    return () => {
      active = false
      controller.abort()
      clearTimeout(timer)
    }
  }, [task])
  async function send(raw, permissionLevel = access.level, view = access.view) {
    const text = raw.trim()
    if (!text || busy || authorizing) return
    request(null)
    const id = ++version.current
    const blocked = sensitive(text)
    follow.current = true
    const question = {
      role: 'user',
      text: blocked ? tr('[Shiding message for security]') : text,
    }
    set((old) => [...old.slice(-78), question])
    type('')
    wait(true)
    let reply
    try {
      if (blocked)
        reply = {
          text: tr(
            'The message seems to contain credentials. It was not sent to the model. Retry without inserting reserved values.',
          ),
        }
      else {
        report('')
        const response = await sendChat(text, current, permissionLevel, view)
        if (id !== version.current) return
        if (response.task_id) {
          sessionStorage.setItem('pilot.ai.task', response.task_id)
          setTask(response.task_id)
          return
        }
        reply = accept(response, text)
      }
    } catch (e) {
      reply = {
        text: e.message
          ? e.message
          : tr('I can’t access the data right now. Try again shortly.'),
      }
    }
    if (id !== version.current) return
    set((old) => [
      ...old,
      {
        ...reply,
        role: 'assistant',
        time: new Date().toLocaleTimeString(locale, {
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
  const commands = useChatCommands({
    input,
    type,
    field,
    enabled: open && !busy && !authorizing,
    copilot,
    mode: access.level,
    conversation: current,
    view: access.view,
  })
  if (!provider) return null
  return (
    <>
      <Button
        className="ai-launch"
        variant="secondary"
        aria-label={tr('AI assistant')}
        title={tr('AI assistant')}
        onClick={() => toggle(true)}
      >
        <Sparkles />
        <span>AI</span>
      </Button>
      {busy && !open && (
        <AssistantProgress
          floating
          progress={progress}
          labels={sourceName}
          expanded={false}
          expand={() => {
            expand(true)
            toggle(true)
          }}
        />
      )}
      <Dialog open={open} onOpenChange={toggle}>
        <DialogContent
          className={
            'ai-drawer ai-server' +
            (terminal ? ' with-terminal' : '') +
            (sidebar ? ' history-visible' : '')
          }
          onEscapeKeyDown={(e) => {
            if (sidebar) {
              e.preventDefault()
              showSidebar(false)
            } else commands.escape(e)
          }}
          onOpenAutoFocus={(e) => {
            e.preventDefault()
            field.current?.focus()
            if (log.current) log.current.scrollTop = log.current.scrollHeight
          }}
        >
          <ConversationHistory
            threads={threads}
            current={current}
            title={title}
            disabled={busy || authorizing || changing}
            select={restore}
            change={change}
            close={() => showSidebar(false)}
          />
          <section className="ai-main" inert={changing}>
            <header>
              <div className="ai-top">
                <Button
                  className="ai-mobile"
                  variant="ghost"
                  aria-label={tr('Show history')}
                  onClick={() => showSidebar(true)}
                >
                  <PanelLeft />
                </Button>
                {messages.length || busy ? (
                  <PilotBot busy={busy} />
                ) : (
                  <span className="ai-mark">
                    <Sparkles />
                  </span>
                )}
                <div className="ai-threads">
                  <DialogTitle title={title}>{title}</DialogTitle>
                  <DialogDescription>
                    {current || progress?.title
                      ? tr('Pilot assistant')
                      : tr('Ask me to check your services.')}
                  </DialogDescription>
                </div>
                <Button
                  variant="ghost"
                  className="ai-mobile"
                  aria-label={tr('New chat')}
                  title={tr('New chat')}
                  disabled={busy || authorizing}
                  onClick={clear}
                >
                  <Plus />
                </Button>
              </div>
              {problem && <small role="alert">{problem}</small>}
            </header>
            <div
              className="ai-log"
              role="log"
              ref={log}
              onScroll={({ currentTarget: el }) => {
                follow.current =
                  el.scrollHeight - el.scrollTop - el.clientHeight < 48
              }}
              aria-label={tr('Conversation')}
              aria-live="polite"
            >
              {!messages.length ? (
                <div className="ai-intro">
                  <PilotBot greeting />
                  <h3>{tr('What do you want to check?')}</h3>
                  <p>
                    {tr(
                      'I can check hosts, services and releases. Each reply shows the data I used.',
                    )}
                  </p>
                  <h4>{tr('Try asking')}</h4>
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
                      <ChatText text={m.text} />
                    </div>
                  ) : (
                    <Reply
                      key={i}
                      item={m}
                      access={access}
                      plans={plans}
                      send={send}
                      busy={busy}
                      canReview={copilot && !observer}
                      close={() => toggle(false)}
                    />
                  ),
                )
              )}
              {permission && copilot && (
                <section className="ai-console-request">
                  <p>{permission.reason}</p>
                  <div className="actions">
                    <Button
                      className={
                        permission.level === 'full'
                          ? 'permission-cta'
                          : undefined
                      }
                      data-level={permission.level}
                      disabled={busy || authorizing}
                      onClick={() => {
                        const resume = (level, view) =>
                          send(
                            permission.question.startsWith('/')
                              ? permission.question
                              : tr(
                                  'Resume the previous task with authorized permissions. Check the status and do not repeat actions already completed.',
                                ) +
                                  ' ' +
                                  selectedMentions(permission.question),
                            level,
                            view,
                          )
                        if (permission.level === 'full')
                          access.ask({
                            resume,
                          })
                        else access.change('copilot', resume)
                      }}
                    >
                      {permission.level === 'full' ? (
                        <>
                          <ShieldAlert size={16} aria-hidden="true" />
                          {tr('Use Full Access')}
                        </>
                      ) : (
                        tr('Allow operations and continue')
                      )}
                    </Button>
                    <Button
                      variant="secondary"
                      disabled={authorizing}
                      onClick={() => request(null)}
                    >
                      {tr('Reject')}
                    </Button>
                  </div>
                </section>
              )}
              {busy && progress?.partial && (
                <div className="ai-reply ai-streaming" aria-live="off">
                  <div className="ai-byline">
                    <Sparkles />
                    Pilot
                  </div>
                  <AssistantMessage text={progress.partial} />
                </div>
              )}
            </div>
            {busy && (
              <AssistantProgress
                progress={progress}
                labels={sourceName}
                expanded={expanded}
                expand={() => expand((v) => !v)}
                stop={
                  task
                    ? () => chatTask(task, true).catch((e) => report(e.message))
                    : null
                }
              />
            )}
            <form
              className="ai-compose"
              onSubmit={(e) => {
                e.preventDefault()
                send(input)
              }}
            >
              <div>
                {commands.menu}
                <textarea
                  maxLength={32000}
                  ref={field}
                  rows={2}
                  placeholder={tr(
                    'Type a message, / for commands or @ to mention a resource…',
                  )}
                  aria-label={tr('Message')}
                  value={input}
                  {...commands.props}
                  onKeyDown={(e) => {
                    if (commands.keyDown(e)) return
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
                  aria-label={tr('Send message')}
                >
                  <Send />
                </Button>
              </div>
              <Permissions
                access={access}
                model={provider}
                enabled={copilot}
                busy={busy}
                dismiss={() => request(null)}
              />
            </form>
          </section>
          {terminal && <AgentConsole access={access} />}
        </DialogContent>
      </Dialog>
    </>
  )
}
