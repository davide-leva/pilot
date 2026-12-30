export function sensitive(text) {
  return /(?:password|passphrase|authorization|api[_ -]?key|token|secret|chiave privata)\s*[:=]\s*\S|Bearer\s+\S+|-----BEGIN .*PRIVATE KEY|:\/\/[^/\s]+:[^/\s]+@/i.test(
    text,
  )
}
