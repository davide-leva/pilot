import { tr, locale } from './i18n.js'
import React, { useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import {
  Archive,
  ArchiveRestore,
  MessageSquare,
  SquarePen,
  Search,
  Trash2,
  X,
} from 'lucide-react'

const stamp = new Intl.DateTimeFormat(locale, {
  day: 'numeric',
  month: 'short',
  hour: '2-digit',
  minute: '2-digit',
})

export function ConversationHistory({
  threads,
  current,
  title,
  disabled,
  select,
  change,
  close,
}) {
  const [archive, showArchive] = useState(false)
  const [query, search] = useState('')
  const [target, confirm] = useState(null)
  const rows = threads.filter(
    (t) =>
      Boolean(t.archived) === archive &&
      t.title.toLowerCase().includes(query.trim().toLowerCase()),
  )
  function open(id) {
    showArchive(false)
    search('')
    close()
    if (!id || id !== current) select(id)
  }
  return (
    <>
      <button
        className="ai-history-mask"
        aria-label={tr('Close history')}
        onClick={close}
        tabIndex={-1}
      />
      <aside className="ai-history" aria-label={tr('Chat History')}>
        <div className="ai-history-head">
          <strong>{tr('Conversations')}</strong>
          <button
            className="ai-mobile"
            aria-label={tr('Hide history')}
            onClick={close}
          >
            <X size={18} />
          </button>
        </div>
        <Button disabled={disabled} onClick={() => open('')}>
          <SquarePen size={16} /> {tr('New chat')}
        </Button>
        <label className="ai-search">
          <Search size={16} />
          <input
            type="search"
            aria-label={tr('Search in chats')}
            placeholder={tr('Search in chats')}
            value={query}
            onChange={(e) => search(e.target.value)}
          />
        </label>
        <div className="ai-history-tabs">
          {[tr('Recent'), tr('Archived')].map((name, i) => (
            <button
              key={name}
              aria-pressed={archive === !!i}
              onClick={() => {
                showArchive(!!i)
                search('')
              }}
            >
              {name}
            </button>
          ))}
        </div>
        <div className="ai-history-list">
          {!rows.length && (
            <p>
              {query
                ? tr('No results')
                : archive
                  ? tr('No chat archived')
                  : tr('No conversation')}
            </p>
          )}
          {rows.map((t) => {
            const active = t.id === current
            const action =
              (archive ? tr('Restore') + ' ' : tr('Archive') + ' ') + t.title
            return (
              <div key={t.id} className="ai-thread" data-active={active}>
                <button
                  className="ai-thread-open"
                  title={archive ? action : t.title}
                  aria-current={active ? 'true' : undefined}
                  aria-label={archive ? action : t.title}
                  disabled={disabled}
                  onClick={() => (archive ? change(t, false) : open(t.id))}
                >
                  {archive ? (
                    <ArchiveRestore size={16} />
                  ) : (
                    <MessageSquare size={16} />
                  )}
                  <span>
                    <b>{active ? title : t.title}</b>
                    <small>
                      {archive
                        ? tr('Restore')
                        : t.updated_at
                          ? stamp.format(new Date(t.updated_at))
                          : ''}
                    </small>
                  </span>
                </button>
                <div className="ai-thread-tools">
                  {!archive && (
                    <button
                      title={action}
                      aria-label={action}
                      disabled={disabled}
                      onClick={() => change(t, true)}
                    >
                      <Archive size={15} />
                    </button>
                  )}
                  <button
                    title={tr('Delete') + ' ' + t.title}
                    aria-label={tr('Delete') + ' ' + t.title}
                    disabled={disabled}
                    onClick={() => confirm(t)}
                  >
                    <Trash2 size={15} />
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      </aside>
      <Dialog
        open={!!target}
        onOpenChange={(v) => {
          if (!v) confirm(null)
        }}
      >
        <DialogContent className="ai-delete">
          <DialogTitle>{tr('Delete the chat?')}</DialogTitle>
          <DialogDescription>
            {tr('The conversation “')}
            {target?.title}
            {tr('” and his messages will be deleted definitively.')}
          </DialogDescription>
          <div>
            <Button variant="ghost" onClick={() => confirm(null)}>
              {tr('Cancel')}
            </Button>
            <Button
              disabled={disabled}
              onClick={() => {
                change(target, null)
                confirm(null)
              }}
            >
              {tr('Delete chat')}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}
