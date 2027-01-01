export const providerNames = {
  cloudflare: 'Cloudflare',
  technitium: 'Technitium',
  npm: 'Nginx Proxy Manager',
}

export function resourceProvider(kind: string, providers?: { kind: string }[]) {
  if (kind !== 'records') return 'npm'
  return providers?.some((p) => p.kind === 'technitium')
    ? 'technitium'
    : 'cloudflare'
}
