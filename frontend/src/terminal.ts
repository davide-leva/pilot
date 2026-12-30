import { tr } from './i18n.ts'
export interface SharedConsole {
  conversation: string
  view: string
  grant: string
  terminal: string
}

export function connectConsole(
  term: Pick<
    import('@xterm/xterm').Terminal,
    'cols' | 'rows' | 'options' | 'write' | 'writeln' | 'onData' | 'onResize'
  >,
  id: string,
  update: (state: 'open' | 'closed' | 'error', message?: string) => void,
  shared?: SharedConsole,
) {
  if (!window.isSecureContext || !/^\d+$/.test(id)) {
    update('error', tr('Open Pilot via HTTPS or localhost to use the console.'))
    return () => {}
  }
  const url = new URL('/api/console/' + id, location.href)
  url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:'
  const ws = new WebSocket(url)
  ws.binaryType = 'arraybuffer'
  const encoder = new TextEncoder()
  let active = false,
    closed = false
  const dimensions = () => ({
    cols: term.cols,
    rows: term.rows,
  })
  const close = () => {
    if (closed) return
    closed = true
    ws.close()
    update('closed')
  }
  const fail = (message) => {
    if (closed) return
    closed = true
    ws.close()
    update('error', message)
  }
  term.options.disableStdin = true
  ws.onopen = () =>
    ws.send(
      JSON.stringify({
        token: sessionStorage.getItem('pilot.session'),
        ...shared,
        ...dimensions(),
      }),
    )
  ws.onmessage = ({ data }) => {
    if (closed) return
    if (typeof data !== 'string') {
      term.write(new Uint8Array(data))
      return
    }
    const event = JSON.parse(data)
    if (event.expired) {
      window.dispatchEvent(new Event('expired'))
      return
    }
    if (event.error) {
      fail(event.error)
      return
    }
    if (event.ready) {
      active = true
      if (event.account && !shared)
        term.writeln(
          tr('Linux access ·') +
            ' ' +
            event.account.replace(/[\x00-\x1f\x7f-\x9f]/g, ''),
        )
      update('open')
      ws.send(JSON.stringify(dimensions()))
    }
  }
  ws.onclose = (e) => {
    if (closed) return
    if (active && e.wasClean) close()
    else
      fail(tr('Unavailable connection. Check the host status and try again.'))
  }
  term.onData((data) => {
    if (!active || ws.readyState !== WebSocket.OPEN) return
    const bytes = encoder.encode(data)
    for (let i = 0; i < bytes.length; i += 16384)
      ws.send(bytes.subarray(i, i + 16384))
  })
  term.onResize((size) => {
    if (active && ws.readyState === WebSocket.OPEN)
      ws.send(JSON.stringify(size))
  })
  return close
}
