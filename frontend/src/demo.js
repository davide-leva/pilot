const ports = [
  3000, 8080, 8096, 8081, 3000, 2283, 32400, 3001, 8000, 9443, 8123, 9000,
]
const hostIP = (i) => '10.0.5.' + (101 + Math.floor(i / 4))
export function initial() {
  const services = [
    'Grafana',
    'Nextcloud',
    'Jellyfin',
    'Vaultwarden',
    'Gitea',
    'Immich',
    'Plex',
    'Uptime',
    'Paperless',
    'Portainer',
    'Home Assistant',
    'MinIO',
  ].map((name, i) => ({
    id: i + 1,
    name,
    domain: name.toLowerCase().replace(' ', '-') + '.avel.space',
    upstream: 'http://' + hostIP(i) + ':' + ports[i],
    docker_env_id: 1 + Math.floor(i / 4),
    docker_container_id: 'demo-' + i,
    tls: true,
    websocket: true,
    enabled: true,
    type: 'managed',
  }))
  const extra = [
    'nas',
    'mail',
    'vpn',
    'www',
    'router',
    '_dmarc',
    'backup',
    'ntp',
    'status',
    'docs',
    'blog',
    'cdn',
  ]
  const records = [
    ...services.map((s) => s.domain),
    ...extra.map((n) => n + '.avel.space'),
  ].map((name, i) => ({
    name,
    provider_id: 'cf-' + i,
    record_type: i === 17 ? 'TXT' : i >= 12 && i % 3 === 1 ? 'CNAME' : 'A',
    value:
      i === 17
        ? 'v=DMARC1; p=none'
        : i >= 12 && i % 3 === 1
          ? 'gateway.avel.space'
          : i < 12
            ? '203.0.113.42'
            : '192.0.2.' + i,
    ttl: i >= 12 && i % 3 === 1 ? 1 : 300,
    type: i < 12 ? 'managed' : i % 2 ? 'external' : 'static',
    id: i + 1,
    enabled: true,
  }))
  const routes = [
    ...services.map((s) =>
      s.id === 3 ? { ...s, upstream: 'http://10.0.5.101:8097' } : { ...s },
    ),
    ...records.slice(12, 17).map((r, i) => ({
      id: r.id,
      domain: r.name,
      type: r.type,
      upstream: 'http://10.0.6.' + (10 + i) + ':8080',
      tls: i !== 4,
      websocket: false,
      enabled: true,
    })),
  ]
  return {
    services,
    routes,
    records: [
      0,
      12,
      1,
      13,
      2,
      14,
      3,
      15,
      ...records.map((_, i) => i).filter((i) => i > 3 && (i < 12 || i > 15)),
    ]
      .filter((i) => i !== 6)
      .map((i) => records[i]),
    certs: routes
      .filter((r) => r.tls && r.id !== 10)
      .map((r, i) => ({
        domain: r.domain,
        provider_id: String(i + 1),
        type: r.type,
        expires_at: new Date(
          Date.now() + (84 - i * 5) * 86400000,
        ).toISOString(),
      })),
  }
}

export function demoHosts() {
  const { services } = initial()
  return ['Harbor', 'Atlas', 'Orion'].map((name, h) => {
    const containers = services.slice(h * 4, h * 4 + 4).map((s, j) => {
      const i = h * 4 + j
      const versions = { 0: ['11.5.1', '11.5.2'], 5: ['1.126.0', '1.127.0'] }[i]
      const app = s.name.toLowerCase().replace(' ', '-')
      return {
        id: s.docker_container_id,
        names: ['/' + app + '-1'],
        image: app + ':' + (versions?.[0] || 'latest'),
        state: 'running',
        image_update: versions
          ? {
              available: true,
              current_version: versions[0],
              latest_version: versions[1],
            }
          : { available: false },
        labels: {
          'com.docker.compose.project': [
            'monitoring',
            'cloud',
            'media',
            'security',
            'dev',
            'photos',
            'media',
            'monitoring',
            'docs',
            'ops',
            'home',
            'storage',
          ][i],
          'com.docker.compose.service': app,
        },
        ports: [
          ports[i],
          ...[
            [9090],
            [],
            [8920],
            [],
            [2222],
            [],
            [],
            [],
            [],
            [9001],
            [],
            [9001],
          ][i],
        ].map((port) => ({
          published: true,
          type: 'tcp',
          public_port: port,
          private_port: port,
        })),
        stats: {
          cpu_usage: [2.4, 6.8, 12.3, 0.3][j] + h,
          ram_usage: ([182, 492, 826, 54][j] + h * 32) * 2 ** 20,
        },
      }
    })
    containers.push({
      id: 'worker-' + h,
      names: ['/backup-worker-1'],
      image: 'backup:stable',
      state: ['exited', 'paused', 'restarting'][h],
      labels: {
        'com.docker.compose.project': 'backup',
        'com.docker.compose.service': 'worker',
      },
      ports: [],
    })
    const workers = { Harbor: 25, Atlas: 9, Orion: 0 }[name]
    for (let replica = 1; replica <= workers; replica++) {
      containers.push({
        id: name.toLowerCase() + '-media-worker-' + replica,
        names: ['/media-worker-' + replica],
        image: 'media-worker:stable',
        state: 'running',
        labels: {
          'com.docker.compose.project': 'media',
          'com.docker.compose.service': 'worker',
        },
        ports: [],
        stats: { cpu_usage: 0.3, ram_usage: 48 * 2 ** 20 },
      })
    }
    if (h === 0) {
      const apps = [
        ['qbittorrent', 8080, 18080],
        ['prowlarr', 9696, 9696],
        ['sonarr', 8989, 8989],
      ]
      for (const name of ['gluetun', ...apps.map(([app]) => app)]) {
        const owner = name === 'gluetun'
        containers.push({
          id: name,
          names: ['/' + name],
          image: name + ':latest',
          state: 'running',
          network_mode: owner
            ? 'vpn_default'
            : name === 'sonarr'
              ? 'container:gluetun'
              : 'service:gluetun',
          labels: {
            'com.docker.compose.project': name === 'sonarr' ? 'media' : 'vpn',
            'com.docker.compose.service': name,
          },
          ports: owner
            ? apps.map(([app, internal, external]) => ({
                app,
                published: true,
                private_port: internal,
                public_port: external,
                type: 'tcp',
                ip: '10.0.5.101',
              }))
            : [],
        })
      }
    }
    return {
      id: h + 1,
      name,
      ipAddr: hostIP(h * 4),
      containers,
      stats: {
        reachable: true,
        disk_usage: [224, 255, 286][h] * 2 ** 30,
        disk_total: 512 * 2 ** 30,
        num_containers: containers.length,
        cpu_usage: [18.6, 32.4, 9.7][h],
        ram_usage: [3.2, 6.7, 2.1][h] * 2 ** 30,
        ram_total: [8, 16, 8][h] * 2 ** 30,
      },
    }
  })
}

export function demoNetwork() {
  const infrastructure = [
    {
      id: 10,
      name: 'Gateway',
      kind: 'router',
      address: '10.0.5.1',
      x: 0,
      y: 189,
      linked_ids: [11],
    },
    {
      id: 11,
      name: 'Switch LAN',
      kind: 'switch',
      address: '10.0.5.2',
      x: 258,
      y: 189,
      linked_ids: [1, 2, 3, 12],
    },
    {
      id: 12,
      name: 'Archivio',
      kind: 'nas',
      address: '10.0.5.20',
      x: 516,
      y: 378,
      linked_ids: [],
    },
  ]
  return [
    ...infrastructure,
    ...demoHosts().map((h, i) => ({
      id: h.id,
      name: h.name,
      kind: 'host',
      address: h.ipAddr,
      x: 516,
      y: i * 126,
      linked_ids: [11],
    })),
  ]
}

export function demoHistory(id) {
  const host = demoHosts().find((h) => String(h.id) === id)
  if (!host) return []
  const { stats } = host
  const now = Math.floor(Date.now() / 30000) * 30000
  let received = 0,
    sent = 0
  return Array.from({ length: 242 }, (_, index) => {
    const step = index - 241,
      t = step + host.id * 74
    const noise = Math.sin(t * 34.7) * Math.sin(t * 1.35)
    const peak = Math.max(0, Math.sin(t * 0.23)) ** 8
    const cpu =
      step === 0
        ? stats.cpu_usage
        : stats.cpu_usage * (1 + 0.25 * Math.sin(t * 0.3) + 0.48 * noise) +
          33 * peak
    const used =
      step === 0
        ? stats.ram_usage
        : Math.round(
            stats.ram_usage *
              (1 + 0.09 * Math.sin(t / 12) + 0.035 * noise + 0.12 * peak),
          )
    const total = 512 * 2 ** 30
    const disk = 38 + host.id * 6 + Math.floor(step / 25) * 0.21 + 0.08 * noise
    received += Math.round(((12 + 8 * noise + 48 * peak) * 30 * 1e6) / 8)
    sent += Math.round(
      ((4 + 3 * noise + 17 * Math.max(0, Math.cos(t * 0.17)) ** 6) * 30 * 1e6) /
        8,
    )
    return {
      node_id: host.id,
      agent_id: 'demo-' + id,
      hostname: host.name.toLowerCase(),
      interval_seconds: 30,
      collected_at: new Date(now + step * 30000).toISOString(),
      metrics: {
        identity: {
          platform: 'Debian',
          platform_version: '13',
          arch: 'amd64',
          kernel_version: '6.12.41-amd64',
          uptime_seconds: host.id * 893200 + 34500 + step * 30,
        },
        cpu: {
          logical_count: host.id === 2 ? 16 : 8,
          usage_percent: cpu,
          temperature_c: Math.round(35 + cpu * 0.4),
          load1: Math.round(cpu * 8) / 100,
        },
        memory: {
          total: stats.ram_total,
          used,
          used_percent: (used / stats.ram_total) * 100,
        },
        disk: {
          filesystems: [
            {
              mountpoint: '/',
              total,
              used: Math.round((total * disk) / 100),
              used_percent: disk,
              fstype: 'ext4',
            },
          ],
        },
        network: {
          interfaces: [{ name: 'eth0', physical: true }],
          io: [0, 1, 2].map((j) => ({
            name: 'eth' + j,
            bytes_recv: Math.floor(received / (1 + j * 2)),
            bytes_sent: Math.floor(sent / (1 + j)),
            drop_in: j,
            drop_out: 0,
            latency_ms: 2 + j,
          })),
        },
      },
    }
  })
}

export function demoInspect(host, container) {
  const stack = container.labels['com.docker.compose.project']
  const service = container.labels['com.docker.compose.service']
  const index = host.containers.indexOf(container)
  const running = container.state === 'running'
  const created = Date.UTC(2026, 10, 1 + index, 9, 20)
  return {
    Id: container.id,
    Created: new Date(created).toISOString(),
    State: {
      Status: container.state,
      StartedAt: new Date(created + 86400000).toISOString(),
      ...(running ? { Health: { Status: 'healthy' } } : {}),
      ...(container.state === 'exited'
        ? {
            FinishedAt: new Date(created + 90000000).toISOString(),
            ExitCode: 0,
          }
        : {}),
    },
    RestartCount: container.state === 'restarting' ? 4 : 0,
    Config: { Image: container.image, Hostname: container.names[0].slice(1) },
    HostConfig: {
      NetworkMode: container.network_mode || stack + '_default',
      RestartPolicy: { Name: 'unless-stopped' },
    },
    NetworkSettings: {
      Networks: /^(service|container):/.test(container.network_mode)
        ? {}
        : {
            [stack + '_default']: {
              IPAddress: running ? '172.20.' + host.id + '.' + (index + 2) : '',
              Gateway: running ? '172.20.' + host.id + '.1' : '',
            },
          },
    },
    Mounts:
      service === 'worker'
        ? []
        : [
            {
              Type: 'volume',
              Name: stack + '_' + service + '_data',
              Destination: '/var/lib/' + service,
              RW: true,
            },
            {
              Type: 'bind',
              Source: '/etc/localtime',
              Destination: '/etc/localtime',
              RW: false,
            },
          ],
  }
}

export function demoInterfaces() {
  return demoNetwork().map((n) => ({
    node_id: n.id,
    collected_at: new Date().toISOString(),
    metrics: {
      network: {
        interfaces: [
          { name: 'eth0', addrs: [n.address + '/24'] },
          ...([1, 2, 11, 12].includes(n.id)
            ? [
                {
                  name: 'eth1',
                  addrs: ['10.0.20.' + n.address.split('.').at(-1) + '/24'],
                },
              ]
            : []),
          ...([1, 3, 10, 11].includes(n.id)
            ? [
                {
                  name: 'eth2',
                  addrs: ['10.0.30.' + n.address.split('.').at(-1) + '/24'],
                },
              ]
            : []),
        ].map((p, j) => ({
          ...p,
          physical: true,
          link_up: true,
          mtu: 1500,
          hardware_addr:
            '02:42:ac:11:' + n.id.toString(16).padStart(2, '0') + ':0' + j,
        })),
      },
    },
  }))
}
