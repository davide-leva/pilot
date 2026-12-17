import { readFileSync } from 'node:fs'
import test from 'node:test'
import assert from 'node:assert/strict'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'

const server = await createServer({
  configFile: false,
  server: { middlewareMode: true, watch: null, hmr: false },
  optimizeDeps: { noDiscovery: true },
})
const { AssistantMessage } = await server.ssrLoadModule(
  '/src/AssistantMessage.jsx',
)
await server.close()
const render = (text) =>
  renderToStaticMarkup(createElement(AssistantMessage, { text }))

test('assistant renders prose, lists, GFM tables and literal code', () => {
  const html = render(
    '## Rete\n\n- **Online**\n\n| Host |\n| --- |\n| `web` |\n\n```sh\ncat <file>\n```',
  )
  for (const fragment of [
    '<h3>Rete',
    '<li><strong>Online',
    '<table>',
    '<td><code>web',
    'cat &lt;file&gt;',
  ])
    assert.ok(html.includes(fragment), html)
})

test('assistant cannot embed HTML, remote images or model-controlled links', () => {
  const html = render(
    '[test](javascript:alert) ![grafico](https://example.org/a) [host](#/admin)\n\n<script>alert(1)</script>',
  )
  assert.match(html, /test grafico host/)
  assert.doesNotMatch(html, /<script|<img|href=|example.org|alert/)
})

test('all examples sent to the model render as AVEL components', () => {
  const prompt = readFileSync(
    new URL('../../internal/server/assistant_format.md', import.meta.url),
    'utf8',
  )
  const html = render(prompt)
  for (const fragment of [
    'avel-status-panel',
    'ai-card',
    'avel-badge--danger',
    'avel-alert--warning',
    '<progress',
    '72%',
  ])
    assert.ok(html.includes(fragment), fragment)
  assert.doesNotMatch(html, /<pre>|<button/)
})

test('invalid, oversized or interactive blocks stay inert', () => {
  const progress = { type: 'Progress', label: 'Disco', value: 50 }
  for (const data of [
    '{',
    'null',
    { type: 'Button' },
    { ...progress, onClick: 'run' },
    { ...progress, value: 101 },
    { ...progress, label: 'x'.repeat(49) },
    { type: 'Card', title: 'Host', rows: [null] },
    { type: 'Alert', title: 'Host', tone: 'custom', text: 'ok' },
  ]) {
    const html = render(
      '```avel-ui\n' +
        (typeof data === 'string' ? data : JSON.stringify(data)) +
        '\n```',
    )
    assert.match(html, /<pre>/)
    assert.doesNotMatch(html, /ai-widget/)
  }
  assert.match(
    render('```json\n' + JSON.stringify(progress) + '\n```'),
    /<pre>/,
  )
})
