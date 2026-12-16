// The demo only interprets these local display commands. It never opens a socket.
export function demoConsole(term, name, update) {
  let input = '',
    active = true
  const prompt = () =>
    term.write('\x1b[32mdemo@' + name + '\x1b[0m:\x1b[34m\uf07b ~\x1b[0m$ ')
  const commands = {
    help: () => 'help  hostname  whoami  date  echo  clear  exit',
    hostname: () => name,
    whoami: () => 'demo',
    date: () => new Date().toLocaleString('it'),
    echo: (args) => args,
    clear: () => {
      term.clear()
    },
    exit: () => close(),
  }
  function close() {
    if (!active) return
    active = false
    update('closed')
  }
  update('open')
  term.writeln('Console simulata · Digita help per i comandi disponibili.')
  prompt()
  term.onData((data) => {
    if (!active || data.startsWith('\x1b')) return
    for (const ch of data) {
      if (ch === '\r' || ch === '\n') {
        term.write('\r\n')
        const [cmd, ...args] = input.trim().split(/\s+/)
        input = ''
        const reply = Object.hasOwn(commands, cmd)
          ? commands[cmd](args.join(' '))
          : cmd
            ? 'Comando non disponibile nella demo. Digita help.'
            : ''
        if (reply) term.writeln(reply)
        if (!active) return
        prompt()
      } else if (ch === '\x03') {
        input = ''
        term.writeln('^C')
        prompt()
      } else if (ch === '\x7f') {
        if (input) {
          input = input.slice(0, -1)
          term.write('\b \b')
        }
      } else if (ch >= ' ' && input.length < 4096) {
        input += ch
        term.write(ch)
      }
    }
  })
  return close
}

export function connectConsole(term, id, update) {
  if (!window.isSecureContext || !/^\d+$/.test(id)) {
    update(
      'error',
      'Apri Pilot tramite HTTPS o localhost per usare la console.',
    )
    return () => {}
  }
  const url = new URL('/api/console/' + id, location.href)
  url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:'
  const ws = new WebSocket(url)
  ws.binaryType = 'arraybuffer'
  const encoder = new TextEncoder()
  let active = false,
    closed = false
  const dimensions = () => ({ cols: term.cols, rows: term.rows })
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
      if (event.account)
        term.writeln(
          'Accesso Linux · ' +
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
      fail(
        'Connessione non disponibile. Controlla lo stato dell’host e riprova.',
      )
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
