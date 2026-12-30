import { tr } from './i18n.ts'
import React, { useEffect, useRef, useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import {
  TriangleAlert,
  Terminal,
  PanelRightClose,
  Eye,
  SlidersHorizontal,
  ShieldAlert,
  Check,
  ChevronDown,
} from 'lucide-react'
import * as Select from '@radix-ui/react-select'
import { consoleAccess, chatPermissionsKey } from './api'

import * as consoleModule from './HostConsole'
const HostConsole = React.lazy(async () => {
  await consoleModule.loadConsoleFont()
  return consoleModule
})

function readModes() {
  try {
    return JSON.parse(sessionStorage.getItem(chatPermissionsKey)) || {}
  } catch {
    return {}
  }
}

export function rememberMode(id, mode) {
  if (!id) return
  const modes = readModes()
  if (mode === 'observer') delete modes[id]
  else modes[id] = mode
  sessionStorage.setItem(chatPermissionsKey, JSON.stringify(modes))
}

export function usePermissions(open, current, choose, report, enabled, busy) {
  const [level, setLevel] = useState('observer'),
    [pending, ask] = useState(null),
    [waiting, wait] = useState(false),
    [sessions, show] = useState([]),
    [panel, inspect] = useState(false),
    [selected, select] = useState(''),
    [legacy, setLegacy] = useState(false)
  const active = useRef(null),
    generation = useRef(0)
  const released = useRef(Promise.resolve())
  function release() {
    generation.current++
    const grant = active.current
    active.current = null
    if (grant)
      released.current = consoleAccess(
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
    inspect(false)
    select('')
    setLegacy(false)
  }
  useEffect(() => {
    window.addEventListener('pagehide', reset)
    return () => {
      window.removeEventListener('pagehide', reset)
      release()
    }
  }, [])
  useEffect(() => {
    if (!open) {
      ask(null)
      // Keep the active task attached until it finishes, even with the drawer hidden.
      if (!busy && (current || waiting)) reset()
      return
    }
    if (!enabled || !current || busy || active.current || waiting) return
    const saved = readModes()[current]
    if (saved === 'full') change('full')
    else setLevel(saved === 'copilot' ? 'copilot' : 'observer')
  }, [open, current, enabled, busy])
  useEffect(() => {
    const grant = active.current
    if (level !== 'full' || !grant) return
    let timer
    let polling = false
    function resume() {
      if (document.hidden || polling || active.current !== grant) return
      clearTimeout(timer)
      poll()
    }
    let lastIds = new Set()
    async function poll() {
      polling = true
      try {
        const result = await consoleAccess(
          grant.conversation_id,
          { renew: grant.id },
          grant.view,
        )
        if (active.current !== grant) return
        const list = result.terminals || []
        const opened = list.find((x) => !lastIds.has(x.id))
        if (opened) {
          select(opened.id)
          inspect(true)
        }
        if (lastIds.size && !list.length) inspect(false)
        lastIds = new Set(list.map((x) => x.id))
        show(list)
        setLegacy(!!result.legacy)
      } catch (e) {
        if (active.current === grant) {
          // Suspended tabs may lose the request while the host goes to sleep.
          // Retry only the heartbeat, never a command or a denied grant.
          if (e instanceof TypeError || e.name === 'TimeoutError') {
            timer = setTimeout(poll, 3000)
            return
          }
          rememberMode(grant.conversation_id, 'observer')
          reset()
          report(tr('Full Access interrupted.') + ' ' + e.message)
        }
        return
      } finally {
        polling = false
      }
      timer = setTimeout(poll, 1000)
    }
    timer = setTimeout(poll, 500)
    document.addEventListener('visibilitychange', resume)
    window.addEventListener('online', resume)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', resume)
      window.removeEventListener('online', resume)
    }
  }, [level])
  async function change(next, resume?: (level: string, view: string) => void) {
    if (waiting) return
    release()
    ask(null)
    show([])
    inspect(false)
    select('')
    setLegacy(false)
    report('')
    if (next !== 'full') {
      rememberMode(current, next)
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
      await released.current
      if (seq !== generation.current) return
      const grant = await consoleAccess(current || 'new', { full: true }, view)
      if (seq !== generation.current) {
        await consoleAccess(grant.conversation_id, { revoke: grant.id }, view)
        return
      }
      active.current = { ...grant, view }
      rememberMode(grant.conversation_id, 'full')
      choose(grant.conversation_id)
      setLevel('full')
      resume?.('full', view)
    } catch (e) {
      if (seq === generation.current) {
        rememberMode(current, level)
        report(e.message)
      }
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
    sessions,
    panel,
    inspect,
    selected,
    select,
    legacy,
    grant: active.current,
    bind: (id) => {
      if (!current && level === 'copilot') rememberMode(id, level)
    },
  }
}

const permissions = {
  observer: [
    Eye,
    tr('Read access'),
    tr('See the data without modifying them.'),
  ],
  copilot: [
    SlidersHorizontal,
    tr('Operations'),
    tr('Make changes to be confirmed.'),
  ],
  full: [
    ShieldAlert,
    tr('Full Access'),
    tr('Performs actions without further confirmation.'),
  ],
} as const

function PermissionPicker({ value, disabled, onValueChange }) {
  const [Icon, title] = permissions[value]
  return (
    <Select.Root
      value={value}
      disabled={disabled}
      onValueChange={onValueChange}
    >
      <Select.Trigger
        className="permission-trigger"
        data-level={value}
        aria-label={tr('Permission of the chat')}
        title={value === 'full' ? tr('Full access to all hosts') : title}
      >
        <Icon size={16} aria-hidden="true" />
        <Select.Value>{title}</Select.Value>
        <Select.Icon asChild>
          <ChevronDown size={14} aria-hidden="true" />
        </Select.Icon>
      </Select.Trigger>
      <Select.Portal>
        <Select.Content
          className="permission-menu"
          position="popper"
          side="top"
          align="end"
          sideOffset={8}
          collisionPadding={10}
        >
          <Select.Viewport>
            <Select.Group>
              <Select.Label className="permission-heading">
                {tr('Chat permissions')}
              </Select.Label>
              {Object.entries(permissions).map(
                ([id, [Symbol, label, hint]]) => (
                  <Select.Item
                    key={id}
                    value={id}
                    textValue={label}
                    className="permission-option"
                    data-level={id}
                  >
                    <span className="permission-symbol">
                      <Symbol size={18} aria-hidden="true" />
                    </span>
                    <span>
                      <Select.ItemText>{label}</Select.ItemText>
                      <small>{hint}</small>
                    </span>
                    <Select.ItemIndicator>
                      <Check size={17} strokeWidth={2.5} aria-hidden="true" />
                    </Select.ItemIndicator>
                  </Select.Item>
                ),
              )}
            </Select.Group>
          </Select.Viewport>
        </Select.Content>
      </Select.Portal>
    </Select.Root>
  )
}

export function Permissions({ access, model, enabled, busy, dismiss }) {
  const { level, waiting, pending, ask, change, panel, inspect } = access
  return (
    <footer className="ai-permissions">
      <span title={model}>{model}</span>
      {level === 'full' && (
        <Button
          type="button"
          aria-label={tr('Agent Console')}
          title={tr('Agent Console')}
          aria-pressed={panel}
          variant="ghost"
          size="sm"
          onClick={() => inspect(!panel)}
        >
          <Terminal size={15} />
          <span className="ai-console-label">Console</span>
        </Button>
      )}
      {!enabled && <small>{tr('The server only allows reading.')}</small>}
      <PermissionPicker
        value={level}
        disabled={!enabled || waiting || (busy && level !== 'full')}
        onValueChange={(v) => {
          if (v === level) return
          dismiss()
          if (v === 'full') ask({})
          else change(v)
        }}
      />
      {level === 'full' && (
        <Button
          type="button"
          variant="secondary"
          size="sm"
          onClick={() => change('observer')}
        >
          {tr('Revoke')}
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
              <TriangleAlert /> {tr('Full Access on all hosts')}
            </DialogTitle>
            <DialogDescription>
              {tr(
                'In this chat, Pilot can manage Docker, recovery, deployments, DNS and proxies without asking for confirmation. It can run shell commands on any enabled host, including hosts that connect later. It can change or delete data without further confirmation using the privileges of the account configured on each host.',
              )}
            </DialogDescription>
            <p>
              {tr(
                'The console shares the shell between you and Pilot. Changes to the directory and variables remain active for both.',
              )}{' '}
              {model}{' '}
              {tr(
                'will receive command output, which may contain sensitive data. This chat keeps Full Access until you revoke it or the session ends. Closing the panel does not stop work in progress. Select Revoke to return to read-only mode.',
              )}
            </p>
            <div className="actions">
              <Button
                type="button"
                variant="secondary"
                onClick={() => ask(null)}
              >
                {tr('Cancel')}
              </Button>
              <Button
                type="button"
                onClick={() => change('full', pending.resume)}
              >
                {tr('Authorize Full Access')}
              </Button>
            </div>
          </DialogContent>
        </Dialog>
      )}
    </footer>
  )
}

export function AgentConsole({ access }) {
  const { sessions, grant, inspect, selected, select, legacy } = access
  const session = sessions.find((x) => x.id === selected) || sessions[0]
  return (
    <aside className="ai-live" aria-label={tr('Agent Console')}>
      <header>
        <strong>{tr('Shared session')}</strong>
        {sessions.length > 1 && (
          <select
            aria-label={tr('Console Host')}
            value={session.id}
            onChange={(e) => select(e.target.value)}
          >
            {sessions.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name}
              </option>
            ))}
          </select>
        )}
        <Button
          variant="ghost"
          aria-label={tr('Hide console')}
          title={tr('Hide console')}
          onClick={() => inspect(false)}
        >
          <PanelRightClose />
        </Button>
      </header>
      {session ? (
        <React.Suspense fallback={<p>{tr('Connection to the console…')}</p>}>
          <HostConsole
            key={session.id}
            host={{ id: String(session.host), name: session.name }}
            shared={{
              conversation: grant.conversation_id,
              view: grant.view,
              grant: grant.id,
              terminal: session.id,
            }}
          />
        </React.Suspense>
      ) : (
        <p>
          {legacy
            ? tr(
                'Update pilot-agent and verify that Bash is installed to share the console.',
              )
            : tr('The console will open at the first command of the agent.')}
        </p>
      )}
      {session && (
        <small>
          {tr(
            'You and Pilot use the same shell. During a Pilot command you can stop it with Ctrl+C. To finish the session use exit or revoke Full Access.',
          )}
        </small>
      )}
    </aside>
  )
}
