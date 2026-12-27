import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { blank, notificationPreview } from './rules.js'

const cases = JSON.parse(
  readFileSync(
    new URL('../../internal/monitor/testdata/messages.json', import.meta.url),
    'utf8',
  ),
)
test('The notification preview uses placeholders, without live matches', () => {
  for (const { rule, preview } of cases)
    assert.equal(notificationPreview(rule, 'it'), preview)
  assert.equal(
    notificationPreview(blank()),
    'The service {service} is offline. Rule triggered «{rule}».',
  )
  assert.equal(
    notificationPreview(blank(), 'it'),
    'Il servizio {service} risulta offline. È scattata la regola «{rule}».',
  )
})

test('Pilot dialogs never fall back to browser prompts', () => {
  for (const file of readdirSync(new URL('.', import.meta.url)).filter((name) =>
    /\.jsx?$/.test(name),
  )) {
    const source = readFileSync(new URL(file, import.meta.url), 'utf8')
    assert.doesNotMatch(
      source,
      /\b(?:window|globalThis)\s*\.\s*(?:alert|prompt|confirm)\s*\(/,
      file,
    )
  }
})
