import { tr } from './i18n.ts'
import React, { useEffect, useRef, useState } from 'react'
import {
  Cpu,
  MemoryStick,
  Eraser,
  Maximize,
  Minimize,
  Power,
  SquareTerminal,
} from 'lucide-react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { percent } from './dockerData'
import { MetricChart } from './MetricChart'
import { connectConsole } from './terminal'
import './console.css'
const font = '"JetBrainsMono Nerd Font Mono"'
export async function loadConsoleFont() {
  // xterm measures its cell grid at open time. Wait for the actual glyph widths.
  await document.fonts?.load('14px ' + font).catch(() => {})
}
function Reading({ charts, icon: Icon, metric, title }) {
  const point = charts.points[charts.hover] || charts.points.at(-1)
  return (
    <div className={'panel console-reading chart ' + metric}>
      <div>
        <div className="line">
          <Icon />
          <h3>{title}</h3>
          <span>15 min</span>
        </div>
        <strong>{percent(point?.[metric])}</strong>
      </div>
      <MetricChart
        {...charts}
        icon={Icon}
        title={title}
        metric={metric}
        compact
      />
    </div>
  )
}
export default function HostConsole({
  host,
  charts,
  error,
  shared,
}: {
  host: { id: string; name: string }
  charts?: import('./MetricChart').ChartSeries
  error?: string
  shared?: import('./terminal').SharedConsole
}) {
  const screen = useRef(null)
  const terminal = useRef(null)
  const close = useRef(null)
  const [attempt, retry] = useState(0)
  const [state, status] = useState('connecting')
  const [detail, describe] = useState('')
  const [expanded, expand] = useState(false)
  const { id, name } = host
  useEffect(() => {
    if (!expanded) return
    const exit = (e) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        expand(false)
      }
    }
    window.addEventListener('keydown', exit, true)
    return () => window.removeEventListener('keydown', exit, true)
  }, [expanded])
  useEffect(() => {
    const term = new Terminal({
      allowProposedApi: false,
      fontFamily:
        font + ', "SFMono-Regular", Consolas, "Liberation Mono", monospace',
      fontSize: 14,
      cursorBlink: true,
      scrollback: 3000,
      theme: {
        background: '#101722',
        foreground: '#e4e9f1',
        cursor: '#91bfed',
        selectionBackground: '#365175',
        green: '#66dbac',
        blue: '#85bdfb',
        yellow: '#f1ca83',
        red: '#ff9598',
      },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(screen.current)
    fit.fit()
    terminal.current = term
    status('connecting')
    describe('')
    let alive = true
    function update(next, text = '') {
      if (!alive) return
      status(next)
      describe(text)
      term.options.disableStdin = next !== 'open'
      if (next === 'open' && !shared) term.focus()
    }
    const disconnect = connectConsole(term, id, update, shared)
    close.current = disconnect
    const observer = new ResizeObserver(() => fit.fit())
    observer.observe(screen.current)
    return () => {
      alive = false
      observer.disconnect()
      disconnect()
      term.dispose()
      terminal.current = null
    }
  }, [id, attempt, shared?.terminal])
  const active = state === 'open' || state === 'connecting'
  return (
    <>
      {charts && (
        <div className="console-readings">
          <Reading charts={charts} title="CPU" metric="cpu" icon={Cpu} />
          <Reading
            charts={charts}
            title="RAM"
            metric="ram"
            icon={MemoryStick}
          />
        </div>
      )}
      {error && <p>{error}</p>}
      <section
        className={'host-console' + (expanded ? ' expanded' : '')}
        aria-label={tr('Interactive console')}
      >
        <div className="console-bar">
          <h2>
            <SquareTerminal />
            Console{expanded || shared ? ' · ' + name : ''}
          </h2>
          <span role="status" data-state={state}>
            {state === 'open'
              ? tr('Connected [feminine]')
              : state === 'connecting'
                ? tr('Connecting…')
                : state === 'error'
                  ? tr('Not available')
                  : tr('Disconnected [feminine]')}
          </span>
          <div>
            <button
              title={tr('Clean consoles')}
              aria-label={tr('Clean consoles')}
              onClick={() => {
                terminal.current?.clear()
                terminal.current?.focus()
              }}
            >
              <Eraser />
            </button>
            <button
              title={expanded ? tr('Collapse') : tr('Expand')}
              aria-label={expanded ? tr('Collapse') : tr('Expand')}
              onClick={() => {
                expand(!expanded)
                terminal.current?.focus()
              }}
            >
              {expanded ? <Minimize /> : <Maximize />}
            </button>
            <button
              className="console-power"
              onClick={() => (active ? close.current?.() : retry((n) => n + 1))}
            >
              <Power />
              {active ? tr('Disconnect [session]') : tr('Reconnect')}
            </button>
          </div>
        </div>
        <div className="console-body">
          <div ref={screen} className="console-screen" />
          {detail && <div className="console-notice">{detail}</div>}
        </div>
      </section>
    </>
  )
}
