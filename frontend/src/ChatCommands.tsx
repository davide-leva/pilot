import { tr } from './i18n.ts'
import React, {
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from 'react'
import {
  Activity,
  Server,
  Globe,
  Network,
  FolderGit2,
  ShieldCheck,
  Box,
  Route,
  Boxes,
  History,
  RotateCcw,
  Terminal,
  Wrench,
} from 'lucide-react'
import { chatMentions, chatTools } from './api'

const kinds = {
  host: ['Host', Server],
  service: [tr('Service'), Activity],
  project: [tr('Project'), FolderGit2],
  stack: ['Stack', Boxes],
  container: ['Container', Box],
  dns: ['DNS', Globe],
  proxy: ['Proxy', Network],
  redirect: ['Redirect', Route],
  path: [tr('Path'), Route],
  stream: ['Stream', Network],
  cert: [tr('Certificate'), ShieldCheck],
}

const mentionToken =
  /@(?:host|service|project|stack|container|dns|proxy|redirect|path|stream|cert):[a-zA-Z0-9._-]+#[a-zA-Z0-9_]+/g
export function selectedMentions(text) {
  return (text.match(mentionToken) || []).join(' ')
}

export function ChatText({ text }) {
  return text
    .split(new RegExp('(' + mentionToken.source + ')', 'g'))
    .map((part, i) => {
      if (i % 2 === 0) return part
      const [kind, name] = part.slice(1).split(':')
      const [label, Icon] = kinds[kind]
      return (
        <span
          className="ai-mention"
          key={i}
          title={part}
          aria-label={label + ' ' + name}
        >
          <Icon size={13} aria-hidden="true" />@{name.split('#')[0]}
        </span>
      )
    })
}

function mentionAt(input, cursor) {
  const prefix = input.slice(0, cursor)
  const match = prefix.match(/(?:^|[\s(])@([\p{L}\p{N}_.:*-]*)$/u)
  if (!match || match[1].length > 120) return null
  const start = cursor - match[1].length - 1
  const before = input.slice(0, start).trim()
  let kind = ''
  if (before.startsWith('/')) {
    if (['/diagnose', '/recover', '/diagnosi', '/ripristina'].includes(before))
      kind = 'service'
    else if (['/console', '/stack'].includes(before)) kind = 'host'
    else return null
  }
  let query = match[1]
  const [scope, term] = query.split(':')
  if (term !== undefined && Object.hasOwn(kinds, scope)) {
    if (kind && kind !== scope) return null
    kind = scope
    query = term
  }
  const tail = input
    .slice(cursor)
    .match(/^[\p{L}\p{N}_.:*-]*(?:#[a-zA-Z0-9_]+)?/u)[0]
  return { start, end: cursor + tail.length, query, kind }
}

const commands = [
  {
    name: '/tools',
    description: tr('Search among the available tools'),
    icon: Wrench,
  },
  {
    name: '/diagnose',
    description: tr('Diagnosis of a service · Service ID'),
    icon: Activity,
  },
  {
    name: '/outcome',
    description: tr('Last chat intervention'),
    icon: History,
  },
  {
    name: '/recover',
    description: tr('Restoration of a service · Service ID'),
    icon: RotateCcw,
    write: true,
  },
  {
    name: '/stack',
    description: tr('Host ID · start, stop or restart · stack'),
    icon: Boxes,
    write: true,
  },
  {
    name: '/console',
    description: tr('Shell in Full Access · Host ID and command'),
    icon: Terminal,
    write: true,
  },
]

export function useChatCommands({
  input,
  type,
  field,
  enabled,
  copilot,
  mode,
  conversation,
  view,
}) {
  const id = useId()
  const list = useRef(null)
  const caret = useRef(null)
  useLayoutEffect(() => {
    if (caret.current === null) return
    const position = caret.current
    caret.current = null
    field.current?.setSelectionRange(position, position)
  }, [input, field])
  const [active, setActive] = useState(-1)
  const [visible, show] = useState(false)
  const [tools, setTools] = useState(null)
  const [cursor, setCursor] = useState(0)
  const [results, setResults] = useState(null)
  const mention = enabled && visible ? mentionAt(input, cursor) : null
  const query = mention?.query,
    kind = mention?.kind
  const searchKey = mention ? kind + '@' + query : ''
  useEffect(() => {
    if (!searchKey) {
      setResults(null)
      return
    }
    let current = true
    const timer = setTimeout(
      () => {
        chatMentions(query, kind)
          .then((items) => {
            if (current) setResults({ key: searchKey, items })
          })
          .catch(() => {
            if (current) setResults({ key: searchKey, items: [], error: true })
          })
      },
      query ? 120 : 0,
    )
    return () => {
      current = false
      clearTimeout(timer)
    }
  }, [searchKey, query, kind])
  const ready = results?.key === searchKey
  const browsing = enabled && visible && /^\/tools(?: [^\n]*)?$/.test(input)
  useEffect(() => {
    if (!browsing) return
    let current = true
    setTools(null)
    chatTools(mode, conversation, view)
      .then(({ tools }) => {
        if (current) setTools(tools || [])
      })
      .catch(() => {
        if (current) setTools([])
      })
    return () => {
      current = false
    }
  }, [browsing, mode, conversation, view])

  const filter = input.slice(6).trim().toLowerCase()
  const rows = mention
    ? ready
      ? results.items.map((row) => ({
          ...row,
          icon: kinds[row.kind]?.[1],
          description: [kinds[row.kind]?.[0], row.detail]
            .filter(Boolean)
            .join(' · '),
        }))
      : []
    : browsing
      ? (tools || []).filter(
          (t) =>
            !filter ||
            (t.name + ' ' + t.description).toLowerCase().includes(filter),
        )
      : enabled && visible && /^\/[a-z]*$/.test(input)
        ? commands.filter(
            (c) => (!c.write || copilot) && c.name.startsWith(input),
          )
        : []
  const open = Boolean(mention) || rows.length > 0
  const title = mention
    ? tr('Mention a resource')
    : browsing
      ? tr('Available tools')
      : tr('Commands')
  const selected = active < rows.length ? active : -1
  useEffect(() => {
    if (!list.current) return
    if (selected < 0) list.current.scrollTop = 0
    else list.current.children[selected]?.scrollIntoView({ block: 'nearest' })
  }, [selected, input, open])

  function close() {
    show(false)
    setActive(-1)
  }
  function choose(row) {
    if (mention) {
      const after = input.slice(mention.end)
      const space = /^[\s,;!?)]/.test(after) ? '' : ' '
      const value = input.slice(0, mention.start) + row.token + space
      if (value.length + after.length > field.current.maxLength) return
      caret.current = value.length
      type(value + after)
      close()
      field.current.focus()
      return
    }
    const value = browsing
      ? '/tools ' + row.name
      : row.name + (row.name === '/outcome' ? '' : ' ')
    type(value)
    close()
    field.current?.focus()
    show(!browsing && row.name === '/tools')
  }
  function keyDown(e) {
    if (!open || e.nativeEvent.isComposing || e.shiftKey) return false
    if (!rows.length) {
      if (mention && !ready && e.key === 'Enter') {
        e.preventDefault()
        return true
      }
      return false
    }
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const next =
        e.key === 'ArrowDown'
          ? selected + 1
          : selected <= 0
            ? rows.length - 1
            : selected - 1
      setActive(next % rows.length)
      return true
    }
    if (
      e.key === 'Tab' ||
      (e.key === 'Enter' &&
        (selected >= 0 || (!browsing && input !== rows[0].name)))
    ) {
      e.preventDefault()
      choose(rows[Math.max(0, selected)])
      return true
    }
    return false
  }
  return {
    keyDown,
    escape(e) {
      if (!open) return
      e.preventDefault()
      close()
    },
    props: {
      onChange(e) {
        setActive(-1)
        show(true)
        setCursor(e.target.selectionStart)
        type(e.target.value)
      },
      onFocus: (e) => {
        setCursor(e.target.selectionStart)
        show(true)
      },
      onSelect: (e) => setCursor(e.target.selectionStart),
      onBlur: close,
      'aria-autocomplete': 'list' as const,
      'aria-controls': open ? id : undefined,
      'aria-activedescendant':
        open && selected >= 0 ? id + '-' + selected : undefined,
    },
    menu: open && (
      <section className="ai-commands">
        <header>
          <strong>{title}</strong>
          <span>{browsing || mention ? rows.length : '↑ ↓ · Tab · Esc'}</span>
        </header>
        <div ref={list} id={id} role="listbox" aria-label={title}>
          {mention && !rows.length && (
            <div role="status" className="ai-mention-empty">
              {!ready
                ? tr('Searching the catalog…')
                : results.error
                  ? tr('Catalog not available')
                  : tr('No resources found')}
            </div>
          )}
          {rows.map((row, i) => {
            const Icon = row.icon || Wrench
            return (
              <button
                key={row.token || row.name}
                id={id + '-' + i}
                type="button"
                role="option"
                tabIndex={-1}
                aria-selected={selected === i}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => choose(row)}
              >
                <Icon size={16} aria-hidden="true" />
                <span>
                  <strong>{row.name}</strong>
                  <span>{row.description}</span>
                </span>
              </button>
            )
          })}
        </div>
      </section>
    ),
  }
}
