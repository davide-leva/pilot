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
import { demo } from './api'
import { percent } from './dockerData'
import { MetricChart } from './MetricChart'
import { connectConsole, demoConsole } from './terminal'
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

export default function HostConsole({ host, charts, error }) {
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
      if (e.key === 'Escape') expand(false)
    }
    window.addEventListener('keydown', exit)
    return () => window.removeEventListener('keydown', exit)
  }, [expanded])
  useEffect(() => {
    const term = new Terminal({
      allowProposedApi: false,
      fontFamily:
        font + ', "SFMono-Regular", Consolas, "Liberation Mono", monospace',
      fontSize: 14,
      lineHeight: 1.28,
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
      if (next === 'open') term.focus()
    }
    const disconnect = demo
      ? demoConsole(term, name, update)
      : connectConsole(term, id, update)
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
  }, [id, attempt])
  const active = state === 'open' || state === 'connecting'
  return (
    <>
      <div className="console-readings">
        <Reading charts={charts} title="CPU" metric="cpu" icon={Cpu} />
        <Reading charts={charts} title="RAM" metric="ram" icon={MemoryStick} />
      </div>
      {error && <p>{error}</p>}
      <section
        className={'host-console' + (expanded ? ' expanded' : '')}
        aria-label="Console interattiva"
      >
        <div className="console-bar">
          <h2>
            <SquareTerminal />
            Console{expanded ? ' · ' + name : ''}
          </h2>
          <span role="status" data-state={state}>
            {state === 'open'
              ? demo
                ? 'Demo locale'
                : 'Connessa'
              : state === 'connecting'
                ? 'Connessione…'
                : state === 'error'
                  ? 'Non disponibile'
                  : 'Disconnessa'}
          </span>
          <div>
            <button
              title="Pulisci console"
              aria-label="Pulisci console"
              onClick={() => {
                terminal.current?.clear()
                terminal.current?.focus()
              }}
            >
              <Eraser />
            </button>
            <button
              title={expanded ? 'Riduci' : 'Espandi'}
              aria-label={expanded ? 'Riduci' : 'Espandi'}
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
              {active ? 'Disconnetti' : 'Riconnetti'}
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
