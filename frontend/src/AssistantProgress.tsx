import { tr } from './i18n.ts'
import React, { useEffect, useRef, useState } from 'react'
import {
  Check,
  ChevronDown,
  ChevronUp,
  Sparkles,
  Square,
  TriangleAlert,
} from 'lucide-react'

type AssistantAction = { step: string; state: string; at: number }
type Labels = Record<string, string>

function duration(ms: number) {
  const seconds = Math.max(0, Math.floor(ms / 1000))
  return Math.floor(seconds / 60) + ':' + String(seconds % 60).padStart(2, '0')
}

export function AssistantProgress({
  progress,
  labels,
  floating = false,
  expand,
  expanded,
  stop,
}: {
  progress: {
    actions?: AssistantAction[]
    started_at?: number
    partial?: string
    step?: string
  }
  labels: Labels
  floating?: boolean
  expand: () => void
  expanded: boolean
  stop?: () => void
}) {
  const [start] = useState(Date.now)
  const [now, tick] = useState(Date.now)
  const list = useRef<HTMLOListElement>(null)
  const actions = progress?.actions || []
  const since = progress?.started_at || start
  const title = progress?.partial
    ? tr('Writing the reply…')
    : labels[progress?.step] || progress?.step || tr('Analyzing your request')
  useEffect(() => {
    const timer = setInterval(() => tick(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])
  useEffect(() => {
    if (expanded && list.current)
      list.current.scrollTop = list.current.scrollHeight
  }, [expanded, actions.length, actions.at(-1)?.at])
  const toggle = (
    <button
      type="button"
      className="ai-work-toggle"
      aria-expanded={expanded}
      onClick={expand}
    >
      <span className="ai-work-orbit">
        <Sparkles size={14} />
      </span>
      <span className="ai-work-label">
        <strong role="status" title={title}>
          {title}
        </strong>
        <small>
          {tr('In progress ·')}{' '}
          {actions.length
            ? actions.length +
              (actions.length === 1 ? ' ' + tr('step') : ' ' + tr('steps'))
            : 'Pilot'}
        </small>
      </span>
      <time>{duration(now - since)}</time>
      {expanded ? <ChevronDown size={16} /> : <ChevronUp size={16} />}
    </button>
  )
  if (floating)
    return <div className="ai-progress ai-work-floating">{toggle}</div>
  return (
    <section className="ai-progress" aria-label={tr('Pilot activity')}>
      <div className="ai-work-head">
        {toggle}
        {stop && (
          <button
            className="ai-work-stop"
            aria-label={tr('Interrupt')}
            type="button"
            title={tr('Interrupt')}
            onClick={stop}
          >
            <Square size={11} fill="currentColor" />
          </button>
        )}
      </div>
      {expanded && (
        <ActionTimeline
          actions={actions}
          labels={labels}
          list={list}
          since={since}
          title={title}
        />
      )}
    </section>
  )
}

export function ActionTimeline({
  actions,
  labels,
  list,
  since,
  title,
}: {
  actions: AssistantAction[]
  labels: Labels
  list?: React.Ref<HTMLOListElement>
  since: number
  title?: string
}) {
  return (
    <ol className="ai-steps" ref={list} aria-label={tr('Assistant steps')}>
      {actions.map(({ step, state, at }, index) => (
        <li key={at + '-' + index} data-state={state}>
          <span
            aria-label={
              state === 'running'
                ? tr('In progress')
                : state === 'warning'
                  ? tr('Needs review')
                  : tr('Finished')
            }
            role="img"
          >
            {state === 'running' ? (
              <i />
            ) : state === 'warning' ? (
              <TriangleAlert size={14} />
            ) : (
              <Check size={14} />
            )}
          </span>
          <span>{labels[step] || step}</span>
          <time>{duration(at - since)}</time>
        </li>
      ))}
      {title && actions.at(-1)?.state !== 'running' && (
        <li data-state="running">
          <span>
            <i />
          </span>
          <span>{title}</span>
        </li>
      )}
    </ol>
  )
}
