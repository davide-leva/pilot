# Pilot localization

English is the source, default and fallback language. **Settings → Language** and the first setup step offer English, Italian, German, French and Spanish. Pilot stores your choice in `localStorage` under `pilot.language`. Save open forms before changing languages. Pilot reloads the page to initialize labels and formatters while keeping the route and session.

## Add a language

1. Copy `en.json` to a new catalog such as `pt.json`. Keep the English keys and translate the values. English provides a fallback during development. Tests require complete catalogs.
2. Import the file in `../i18n.js` and add an entry such as `pt: { name: 'Português', locale: 'pt-PT', messages: pt }` to `languages`. The selector reads this registry.
3. For chat, add the language code and English name to `chatLanguages` in `internal/server/assistant_language.go`. Create `internal/server/locales/pt.json` using the keys from `internal/server/locales/it.json`. Preserve Go placeholders such as `%s` and `%v`, whitespace and Markdown delimiters. Include the English tool descriptions from `chatToolHelp`. The server embeds the catalogs at build time.
4. Run `npm test` and `npm run build` in `frontend`, then run `sh deploy/test.sh` from the repository root with Docker available. Check long strings, dates, decimal separators and the mobile menu. The Playwright tests in `e2e/login.cjs` and `e2e/activity.cjs` use mock APIs.

## Write interface text

Use `tr('Save')` for visible text, accessible labels and errors. Add the key to `en.json` and a translation to each catalog. The Avel component provider uses the same catalog, including OTP labels. Tests check static keys, catalog parity and parameters. Use complete sentences with named parameters so translators can reorder words.

```js
tr('Step {step} of {total}', { step, total: steps.length })
tr('{count} operations', { count: usage.calls })
```

For plurals, use an object with the language’s `Intl.PluralRules` categories and always include `other`. Add context to keys that need different translations. For example, `Active` and `Active [feminine]` both display as `Active` in English. Format dates and numbers using `locale` from `../i18n.js`.

Preserve protocol identifiers, form values, resource names and user content. Use `serverText` only for known messages and values that APIs still return in Italian. Matching is exact. Unrecognized dynamic text stays in its original language.

## Chat language

The client sends `X-Pilot-Language` with each new chat request. The server falls back to English for missing or unregistered values. The language stays with the turn during asynchronous execution. OpenAI and Ollama receive instructions for both the reply and the title. Guided responses use the local catalog. Existing conversations switch languages on the next turn. History, commands and console output stay unchanged.
