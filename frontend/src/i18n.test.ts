import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import {
  resolveLanguage,
  languages,
  translate,
  serverText,
  language,
} from './i18n.ts'

test('language fallback and API messages', () => {
  assert.equal(language, 'en')
  assert.equal(
    serverText('Codice non valido o scaduto. Genera un nuovo codice e riprova.', 'en'),
    'Invalid or expired code. Generate a new code and try again.',
  )
  for (const code of [null, 'xx', 'constructor', '__proto__']) {
    assert.equal(resolveLanguage(code), 'en')
    assert.equal(translate(code, 'Services'), 'Services')
  }
  assert.equal(translate('it', 'Services'), 'Servizi')
  assert.equal(
    serverText('Credenziali non valide', 'en'),
    'Invalid credentials',
  )
  assert.equal(
    serverText('custom backend message', 'it'),
    'custom backend message',
  )
  assert.equal(translate('en', undefined), undefined)
})

test('interpolation, plural rules and number formats', () => {
  const format = (lang, count) =>
    translate(lang, '{count} operations', { count })
  assert.equal(format('it', 1), '1 operazione')
  assert.equal(format('it', 12500), '12.500 operazioni')
  assert.equal(format('en', 1), '1 operation')
  assert.equal(format('en', 12500), '12,500 operations')
  assert.equal(translate('it', '{value}', { value: '$&{other}' }), '$&{other}')
})

test('catalogs preserve placeholders and supply a plural fallback', () => {
  const fields = (text) => text.match(/\{\w+\}/g)?.sort() ?? []
  for (const { messages } of Object.values(languages)) {
    for (const [source, entry] of Object.entries(messages)) {
      if (typeof entry !== 'string') assert.ok(entry.other, source)
      for (const text of typeof entry === 'string'
        ? [entry]
        : Object.values(entry)) {
        assert.ok(text.trim(), source)
        assert.deepEqual(fields(text), fields(source), source)
      }
    }
  }
})

test('context preserves Italian agreement and English fallback', () => {
  assert.equal(translate('it', 'Active [feminine]'), 'Attiva')
  assert.equal(translate('it', 'Active'), 'Attivo')
  assert.equal(translate('xx', 'Active [feminine]'), 'Active')
  assert.equal(
    translate('it', 'New untranslated text'),
    'New untranslated text',
  )
  assert.equal(serverText('Pannello', 'en'), 'Panel')
  assert.equal(serverText('Pannello', 'it'), 'Pannello')
  for (const [code, { messages }] of Object.entries(languages)) {
    assert.equal(resolveLanguage(code), code)
    assert.deepEqual(
      Object.keys(messages).sort(),
      Object.keys(languages.en.messages).sort(),
      code,
    )
  }
})

test('Translations preserve command names, configuration keys and paths', () => {
  const tokens =
    /PILOT_[A-Z_]+|docker exec pilot \/pilot-server setup-code|API_KEY|(?:read|write):[a-z]+|(?:pilot|compose)\.yml|\.pilot|\/api|\/health|DNS-01/g
  for (const [code, { messages }] of Object.entries(languages)) {
    for (const [key, source] of Object.entries(languages.en.messages)) {
      if (typeof source !== 'string') continue
      for (const token of source.match(tokens) ?? []) {
        assert.ok(messages[key].includes(token), code + ' ' + key + ' ' + token)
      }
    }
  }
})

test('English covers static UI messages', () => {
  const base = new URL('./', import.meta.url)
  for (const file of readdirSync(base).filter((file) =>
    /^[^.]+\.tsx?$/.test(file),
  )) {
    const source = readFileSync(new URL(file, base), 'utf8')
    for (const [, , message] of source.matchAll(
      /\btr\(\s*(['"])((?:\\.|(?!\1).)*?)\1\s*[,)]/g,
    )) {
      assert.ok(
        Object.hasOwn(
          languages.en.messages,
          message.replace(/\\(['"])/g, '$1'),
        ),
        file + ' ' + message,
      )
    }
  }
})
