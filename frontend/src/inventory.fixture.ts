// Small, isolated API fixtures for inventory tests.
export function hosts() {
  return ['Harbor', 'Atlas'].map((name, i) => ({
    id: i + 1,
    name,
    ipAddr: '10.0.5.' + (101 + i),
    stats: { reachable: true, num_containers: 14 } as {
      reachable: boolean
      num_containers?: number
    },
    containers: [
      {
        id: 'app-' + i,
        names: [i ? '/immich-1' : '/grafana-1'],
        state: 'running',
        image_update: { available: true } as {
          available: boolean
          stale?: boolean
        },
        labels: { 'com.docker.compose.project': 'media' },
        ports: [
          { published: true, public_port: 3000, type: 'tcp', ip: '0.0.0.0' },
        ],
      },
    ],
  }))
}
export const services: {
  id?: number
  name?: string
  docker_env_id: number
  docker_container_id?: string
  upstream?: string
}[] = [
  {
    name: 'Grafana',
    docker_env_id: 1,
    docker_container_id: 'app-0',
    upstream: 'http://10.0.5.101:3000',
  },
  ...[1, 2, 3, 4].map((id) => ({ id, docker_env_id: 2 })),
]
export const nodes = [1, 2, 3, 10, 11, 12].map((id, i) => ({
  id,
  name: ['Harbor', 'Atlas', 'Storage', 'Gateway', 'Switch LAN', 'Other'][i],
  kind: id === 11 ? 'switch' : 'host',
  address: '10.0.5.' + (100 + id),
  linked_ids: id === 11 ? [] : [11],
}))
export const interfaces = nodes.map(({ id, address }) => ({
  node_id: id,
  metrics: {
    network: {
      interfaces: [
        { name: 'eth0', addrs: [address + '/24'] },
        ...([1, 2, 11, 12].includes(id)
          ? [{ name: 'eth1', addrs: ['10.0.20.' + (100 + id) + '/24'] }]
          : []),
        ...([1, 3, 10, 11].includes(id)
          ? [{ name: 'eth2', addrs: ['10.0.30.' + (100 + id) + '/24'] }]
          : []),
      ],
    },
  },
}))
