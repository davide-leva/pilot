import test from 'node:test'
import assert from 'node:assert/strict'
import { demoConsole } from './terminal.js'

test('Local console stays simulated and closes on exit', () => {
  let input, output = '', state
  const term = {
    onData(fn) { input = fn },
    write(data) { output += data },
    writeln(data) { output += data + '\n' },
    clear() { output = '' },
  }
  demoConsole(term, 'Harbor', next => { state = next })
  assert.equal(state, 'open')
  input('hostname\r')
  assert.match(output, /Harbor\n/)
  input('unknown\r')
  assert.match(output, /non disponibile/)
  input('exit\r')
  assert.equal(state, 'closed')
  const last = output
  input('whoami\r')
  assert.equal(output, last)
})
