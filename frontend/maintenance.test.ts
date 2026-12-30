import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { AvelLogo } from '@avel/ui'

const asset = (ext: 'html' | 'js') =>
  readFileSync(
    new URL('../internal/catalog/maintenance.' + ext, import.meta.url),
    'utf8',
  )

test('The standalone page embeds the unmodified AVEL wordmark', () => {
  const logo = renderToStaticMarkup(
    createElement(AvelLogo, { decorative: true }),
  )
  assert.ok(asset('html').includes(logo))
  assert.ok(asset('js').includes(logo))
})

test('SSE cancels a short maintenance window and never resubmits POST', () => {
  for (const method of [null, 'POST', 'GET']) {
    let source: { onmessage: (event: { data: string }) => void },
      reloads = 0,
      banner: object | null,
      tick: (() => void) | null
    const clock = { textContent: '', animate() {} }
    runInNewContext(asset('js'), {
      document: {
        currentScript: {
          hasAttribute: () => !!method,
          dataset: { maintenance: method },
        },
        querySelector: () => ({}),
        createElement: () => ({
          attachShadow: () => ({ querySelector: () => clock }),
          style: {},
          remove() {
            banner = null
          },
        }),
        body: {
          append: (node: object) => {
            banner = node
          },
        },
      },
      location: { reload: () => reloads++ },
      addEventListener() {},
      clearTimeout,
      clearInterval() {
        tick = null
      },
      setInterval: (fn: () => void) => {
        tick = fn
      },
      EventSource: class {
        declare onmessage: (event: { data: string }) => void
        constructor(path: string) {
          assert.equal(path, '/.pilot/maintenance-events')
          source = this
        }
        close() {}
      },
    })
    if (method === 'POST') {
      assert.equal(source, undefined)
      continue
    }
    source.onmessage({ data: 'on:10' })
    if (!method) {
      assert.ok(banner)
      assert.match(clock.textContent, /10 s/)
      source.onmessage({ data: 'off' })
      assert.equal(banner, null)
      assert.equal(tick, null)
      assert.equal(reloads, 0)
      source.onmessage({ data: 'on:0' })
    } else {
      assert.equal(reloads, 0)
      source.onmessage({ data: 'off' })
    }
    assert.equal(reloads, 1)
  }
})
