import { demoInterfaces } from './demo.js'
export const initial = {
  sources: [
    {
      id: '1/vpn',
      repo: 'https://git.example.org/infra/vpn.git',
      path: 'compose.yaml',
      branch: 'main',
      revision: '8da219e',
      history: [
        {
          revision: '42feb90',
          date: '2026-12-01T10:00:00Z',
          branch: 'main',
          path: 'compose.yaml',
          repo: 'https://git.example.org/infra/vpn.git',
          refs: [],
        },
      ],
    },
  ],
  rules: [
    {
      id: 'web',
      name: 'Studio',
      kind: 'Proxy',
      domain: 'studio.avel.space',
      path: '/',
      target: 'http://10.0.5.102:3000',
      ws: true,
      headers: 'X-Forwarded-Proto: https',
    },
    {
      id: 'api',
      name: 'Studio',
      kind: 'Proxy',
      domain: 'studio.avel.space',
      path: '/mcp',
      target: 'http://10.0.5.102:3003',
      external: true,
    },
    {
      id: 'redirect',
      name: 'Studio',
      kind: 'Redirect',
      domain: 'studio.avel.space',
      path: '/preview',
      target: 'https://prstudio.avel.space/',
      status: '302',
      query: true,
    },
    {
      id: 'gitea',
      name: 'Gitea',
      kind: 'Proxy',
      domain: 'gitea.avel.space',
      path: '/',
      target: 'http://10.0.5.102:3000',
    },
    {
      id: 'git',
      name: 'Gitea',
      kind: 'TCP',
      host: 1,
      ip: '10.0.20.101',
      port: '22',
      target: '10.0.5.102',
      toPort: '2222',
    },
  ],
  bindings: {},
  vault: null,
}

export function proxyInventory(hosts) {
  const interfaces = demoInterfaces().flatMap((n) => {
    const host = hosts.find((h) => h.id === n.node_id)
    return host
      ? n.metrics.network.interfaces.map((i) => ({
          host: host.id,
          name: host.name + ' / ' + i.name,
          ip: i.addrs[0].split('/')[0],
        }))
      : []
  })
  const listeners = hosts.flatMap((h) => [
    {
      host: h.id,
      ip: h.id === 1 ? h.ipAddr : '0.0.0.0',
      name: 'SSH amministrativo',
      kind: 'TCP',
      port: 22,
    },
    ...[80, 443].map((port) => ({
      host: h.id,
      ip: '0.0.0.0',
      name: 'Proxy HTTP(S)',
      kind: 'TCP',
      port,
    })),
    ...h.containers.flatMap((c) =>
      c.ports
        .filter((p) => p.published)
        .map((p) => ({
          host: h.id,
          ip: p.ip || '0.0.0.0',
          name: c.names[0],
          kind: p.type.toUpperCase(),
          port: p.public_port,
        })),
    ),
  ])
  return { interfaces, listeners }
}
