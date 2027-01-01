export const providerNames = {
  cloudflare: 'Cloudflare',
  technitium: 'Technitium',
  npm: 'Nginx Proxy Manager',
}

export function resourceProvider(kind: string, providers?: { kind: string; domain_scope?: boolean }[]) {
  if (kind !== 'records') return 'npm'
  const enabled = providers?.find((p) => p.kind === 'technitium' && p.domain_scope)
    ?? providers?.find((p) => p.kind === 'cloudflare' && p.domain_scope)
  if (enabled) return enabled.kind
  return providers?.some((p) => p.kind === 'technitium')
    ? 'technitium'
    : 'cloudflare'
}
