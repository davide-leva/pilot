export interface Service {
  id: number
  name: string
  domain: string
  upstream: string
  tls: boolean
  docker_env_id?: number
  docker_container_id?: string
  docker_name?: string
  websocket?: boolean
  host_id?: number
  maintenance?: boolean
  maintenance_manual?: boolean
  maintenance_auto?: string
  maintenance_until?: string
  maintenance_page?: string
  maintenance_managed?: boolean
  paths?: { path: string; upstream: string }[]
}

export interface DockerHost {
  id: number
  name: string
  hostNodeId?: number
  stats?: { reachable: boolean; num_containers?: number }
  containers?: object[]
}

export interface Inventory {
  services?: Service[]
  docker?: DockerHost[]
  providers?: {
    kind: string
    status: string
    checked_at?: string
    counts?: Record<string, number>
    writable?: boolean
    service_writable?: boolean
    dns01?: boolean
    domain_scope?: boolean
    acme_scope?: boolean
    secret_id?: number
  }[]
  routes?: { service_id?: number; domain: string; upstream: string }[]
  network?: object[]
  interfaces?: import('./metrics').Snapshot[]
  gateway?: { router?: object }
  topology?: object
}
