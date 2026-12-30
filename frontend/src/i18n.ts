import de from './locales/de.json' with { type: 'json' }
import fr from './locales/fr.json' with { type: 'json' }
import es from './locales/es.json' with { type: 'json' }
import it from './locales/it.json' with { type: 'json' }
import en from './locales/en.json' with { type: 'json' }

// The English source message is also the fallback for incomplete catalogs.
export const languages = {
  en: { name: 'English', locale: 'en-GB', messages: en },
  it: { name: 'Italiano', locale: 'it-IT', messages: it },
  de: { name: 'Deutsch', locale: 'de-DE', messages: de },
  fr: { name: 'Français', locale: 'fr-FR', messages: fr },
  es: { name: 'Español', locale: 'es-ES', messages: es },
}
export const defaultLanguage = 'en'
const storageKey = 'pilot.language'
export type Language = keyof typeof languages
type Values = Record<string, string | number> & { count?: number }
export function resolveLanguage(value: unknown): Language {
  return typeof value === 'string' && Object.hasOwn(languages, value)
    ? (value as Language)
    : defaultLanguage
}

function initialLanguage() {
  try {
    return resolveLanguage(window.localStorage.getItem(storageKey))
  } catch {
    return defaultLanguage
  }
}

export const language = initialLanguage()
export const { locale } = languages[language]
// AVEL accepts plain strings. Pilot resolves plural forms in translate().
export const uiMessages = Object.fromEntries(
  Object.entries(languages[language].messages).filter(
    (entry): entry is [string, string] => typeof entry[1] === 'string',
  ),
)
if (typeof document !== 'undefined') document.documentElement.lang = language

export function changeLanguage(value: string) {
  const next = resolveLanguage(value)
  if (next === language) return
  window.localStorage.setItem(storageKey, next)
  // Reinitialize module-level labels and Intl formatters while keeping the route.
  window.location.reload()
}

export function translate(
  code: string,
  message: string,
  values?: Values,
): string {
  if (typeof message !== 'string') return message
  const requested = languages[resolveLanguage(code)]
  const { messages, locale } = Object.hasOwn(requested.messages, message)
    ? requested
    : languages[defaultLanguage]
  let text = Object.hasOwn(messages, message) ? messages[message] : message
  if (typeof text === 'object') {
    const category = new Intl.PluralRules(locale).select(values?.count)
    text = text[category] ?? text.other
  }
  if (!values || typeof text !== 'string') return text
  return text.replace(/\{(\w+)\}/g, (match, key) =>
    Object.hasOwn(values, key)
      ? typeof values[key] === 'number'
        ? values[key].toLocaleString(locale)
        : values[key]
      : match,
  )
}
export const tr = (message: string, values?: Values) =>
  translate(language, message, values)

// Pilot still sends some API errors, rule phrases and enum values in Italian.
// Only translate known values at the presentation boundary. Never change requests.
const serverKeys = new Map(
  Object.entries(it)
    .filter(([, text]) => typeof text === 'string')
    .map(([key, text]) => [text, key]),
)
export function serverText(text: string, code: string = language) {
  const key = Object.hasOwn(en, text) ? text : serverKeys.get(text)
  return key === undefined ? text : translate(code, key)
}
