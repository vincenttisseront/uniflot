export interface LinkKey {
  id: string
  label: string
  status: string
  scope: string
  rpm: number
  cidrs: string[]
  models: string[]
  tools: string[]
}

export interface LinkProfile {
  name: string
  enabled: boolean
  json: boolean
  localOnly: boolean
  maxContext: number
  members: string[]
  allModels: boolean
}

export interface LinkService {
  id: string
  name: string
  host: string
  kind: string
  state: string
  stateLabel: string
  active: number
  capacity: number
  models: string[]
  probe: string
  admission: string
}

export interface LinkHost {
  name: string
  score: string
  gpu: string
  agent: string
}

export interface LinkRefusal {
  kind: string
  keyId: string
  keyLabel: string
  host: string
  serviceId: string
  model: string
  at: number
  reason: string
}

export interface LinkFailover {
  chosenId: string
  skippedIds: string[]
  model: string
  host: string
}

export interface LinkTrial {
  context: number
  json: boolean
  localOnly: boolean
}

export interface LinkInput {
  keys: LinkKey[]
  profiles: LinkProfile[]
  services: LinkService[]
  hosts: LinkHost[]
  refusals: LinkRefusal[]
  failovers: LinkFailover[]
  query: string
  incident: boolean
  trial: LinkTrial | null
  now: number
}

export interface GraphNode {
  key: string
  kind: 'app' | 'profile' | 'service' | 'host' | 'mcp' | 'ghost'
  name: string
  hostName: string
  serviceName: string
  title: string
  sub: string
  foot: string
  x: number
  y: number
  w: number
  h: number
  state: string
  hint: string
  barred: boolean
  outside: boolean
  ghost: boolean
  places: string
  bar: number
  barMax: number
}

export interface GraphEdge {
  key: string
  from: string
  to: string
  d: string
  hint: string
  width: number
  bad: boolean
  warn?: boolean
  failover: boolean
  ghost: boolean
  barred: boolean
}

export interface GraphModel {
  width: number
  height: number
  nodes: GraphNode[]
  edges: GraphEdge[]
  labels: { text: string; x: number }[]
  frame: { x: number; y: number; w: number; h: number; label: string } | null
  emptyShape: boolean
  incidentClear: boolean
  summary: string
}

const BOX_H = 76
const GAP = 12
const PAD = 20
const TOP = 44
const COL_GAP = 78
const BAR_MAX = 120
const RECENT_MS = 15 * 60 * 1000

const EMPTY: GraphModel = {
  width: 720,
  height: 160,
  nodes: [],
  edges: [],
  labels: [],
  frame: null,
  emptyShape: false,
  incidentClear: false,
  summary: '',
}

function clip(value: string, max: number) {
  const text = (value || '').replace(/\s+/g, ' ').trim()
  if (text.length <= max) return text
  return `${text.slice(0, Math.max(1, max - 1))}…`
}

function fold(value: string) {
  return value.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')
}

function rpmLabel(rpm: number) {
  return rpm > 0 ? `${rpm}/min` : 'illimité'
}

function curve(x1: number, y1: number, x2: number, y2: number) {
  const mid = Math.round((x1 + x2) / 2)
  return `M ${x1} ${y1} C ${mid} ${y1}, ${mid} ${y2}, ${x2} ${y2}`
}

function sideCurve(x: number, y1: number, y2: number) {
  const bulge = x + 46
  return `M ${x} ${y1} C ${bulge} ${y1}, ${bulge} ${y2}, ${x} ${y2}`
}

function profileServes(profile: LinkProfile, service: LinkService) {
  if (!profile.enabled) return false
  if (profile.allModels || (profile.members.length === 0 && profile.name.toLowerCase() === 'auto')) return true
  const models = new Set(service.models.map((m) => m.toLowerCase()))
  return profile.members.some((member) => models.has(member.toLowerCase()) || service.name.toLowerCase() === member.toLowerCase())
}

function keyUses(key: LinkKey, profile: LinkProfile) {
  if (key.status === 'revoked' || !profile.enabled) return false
  if (key.scope === 'models' && key.models.length) {
    if (profile.allModels) return true
    const wanted = new Set(key.models.map((m) => m.toLowerCase()))
    return profile.members.some((member) => wanted.has(member.toLowerCase()))
  }
  return true
}

function trialOn(trial: LinkTrial | null) {
  return !!trial && (trial.context > 0 || trial.json || trial.localOnly)
}

function profileOk(profile: LinkProfile, trial: LinkTrial | null) {
  if (!profile.enabled) return false
  if (!trialOn(trial) || !trial) return true
  if (trial.json && !profile.json) return false
  if (trial.localOnly && !profile.localOnly) return false
  if (trial.context > 0 && profile.maxContext > 0 && profile.maxContext < trial.context) return false
  return true
}

function probeIssue(service: LinkService) {
  const probe = service.probe || ''
  if (/127\.0\.0\.1|localhost/i.test(probe)) return 'Ollama en 127.0.0.1'
  if (service.state === 'down' && probe) return clip(probe, 72)
  if (service.state === 'down') return 'service down'
  if (service.admission && service.admission !== 'admitting') return 'admission fermée'
  return ''
}

function forKey(refusals: LinkRefusal[], key: LinkKey) {
  return refusals.filter((r) => r.keyId === key.id || (r.keyLabel && r.keyLabel === key.label))
}

function recent(refusals: LinkRefusal[], now: number, key: LinkKey) {
  return forKey(refusals, key).filter((r) => now - r.at <= RECENT_MS)
}

function heat(service: LinkService, refusals: LinkRefusal[], now: number) {
  const extra = refusals.filter((r) => r.serviceId === service.id && now - r.at <= RECENT_MS).length
  return service.active + extra
}

function keyHit(key: LinkKey, query: string) {
  return fold([key.label, key.scope, ...key.cidrs, ...key.models, ...key.tools].join(' ')).includes(query)
}

function expandQuery(input: LinkInput) {
  const query = fold(input.query.trim())
  if (!query) return input
  const llm = input.services.filter((s) => s.kind !== 'mcp')
  const profiles = input.profiles.filter((p) => p.enabled)
  const keyIds = new Set<string>()
  const profileNames = new Set<string>()
  const serviceIds = new Set<string>()
  const hostNames = new Set<string>()

  function keepKey(key: LinkKey) {
    keyIds.add(key.id)
    for (const profile of profiles) {
      if (!keyUses(key, profile)) continue
      profileNames.add(profile.name)
      for (const service of llm) {
        if (!profileServes(profile, service)) continue
        serviceIds.add(service.id)
        if (service.host) hostNames.add(service.host)
      }
    }
  }
  function keepHost(name: string) {
    hostNames.add(name)
    for (const service of llm.filter((s) => s.host === name)) {
      serviceIds.add(service.id)
      for (const profile of profiles) {
        if (!profileServes(profile, service)) continue
        profileNames.add(profile.name)
        for (const key of input.keys) {
          if (keyUses(key, profile)) keyIds.add(key.id)
        }
      }
    }
  }

  for (const key of input.keys) if (keyHit(key, query)) keepKey(key)
  for (const profile of profiles) {
    const hay = fold([profile.name, ...profile.members].join(' '))
    if (hay.includes(query)) {
      profileNames.add(profile.name)
      for (const key of input.keys) if (keyUses(key, profile)) keyIds.add(key.id)
      for (const service of llm) {
        if (!profileServes(profile, service)) continue
        serviceIds.add(service.id)
        if (service.host) hostNames.add(service.host)
      }
    }
  }
  for (const service of llm) {
    const hay = fold([service.name, service.host, service.probe, ...service.models].join(' '))
    if (hay.includes(query)) {
      serviceIds.add(service.id)
      if (service.host) keepHost(service.host)
    }
  }
  for (const host of input.hosts) {
    if (fold([host.name, host.gpu, host.agent].join(' ')).includes(query)) keepHost(host.name)
  }

  return {
    ...input,
    keys: input.keys.filter((k) => keyIds.has(k.id)),
    profiles: input.profiles.filter((p) => profileNames.has(p.name)),
    services: input.services.filter((s) => serviceIds.has(s.id) || (s.kind === 'mcp' && input.keys.some((k) => keyIds.has(k.id) && k.tools.length > 0))),
    hosts: input.hosts.filter((h) => hostNames.has(h.name)),
  }
}

function expandIncident(input: LinkInput) {
  if (!input.incident) return { input, clear: false }
  const llm = input.services.filter((s) => s.kind !== 'mcp')
  const badServices = new Set(llm.filter((s) => s.state === 'down' || s.state === 'drain').map((s) => s.id))
  const badKeys = new Set<string>()
  for (const refusal of input.refusals) {
    if (refusal.kind !== 'ip_forbidden' && refusal.kind !== 'client_quota') continue
    if (input.now - refusal.at > RECENT_MS) continue
    const key = input.keys.find((k) => k.id === refusal.keyId || k.label === refusal.keyLabel)
    if (key) badKeys.add(key.id)
    if (refusal.serviceId) badServices.add(refusal.serviceId)
  }
  if (badServices.size === 0 && badKeys.size === 0) return { input, clear: true }

  const profiles = input.profiles.filter((p) => p.enabled)
  const keyIds = new Set<string>(badKeys)
  const profileNames = new Set<string>()
  const serviceIds = new Set<string>(badServices)
  const hostNames = new Set<string>()

  for (const service of llm) {
    if (!serviceIds.has(service.id)) continue
    if (service.host) hostNames.add(service.host)
    for (const profile of profiles) {
      if (!profileServes(profile, service)) continue
      profileNames.add(profile.name)
      for (const key of input.keys) {
        if (keyUses(key, profile)) keyIds.add(key.id)
      }
    }
  }
  for (const key of input.keys) {
    if (!keyIds.has(key.id)) continue
    for (const profile of profiles) {
      if (!keyUses(key, profile)) continue
      profileNames.add(profile.name)
    }
  }

  return {
    clear: false,
    input: {
      ...input,
      keys: input.keys.filter((k) => keyIds.has(k.id)),
      profiles: input.profiles.filter((p) => profileNames.has(p.name)),
      services: input.services.filter((s) => serviceIds.has(s.id)),
      hosts: input.hosts.filter((h) => hostNames.has(h.name)),
    },
  }
}

function ghostModel(): GraphModel {
  const cols = [
    { key: 'g:key', title: 'Clé', sub: 'nom + IP' },
    { key: 'g:profile', title: 'Profil auto', sub: 'promesse' },
    { key: 'g:service', title: 'Service', sub: 'à enrôler' },
    { key: 'g:host', title: 'Hôte', sub: 'à découvrir' },
  ]
  const w = 200
  const nodes: GraphNode[] = cols.map((col, i) => ({
    key: col.key,
    kind: 'ghost',
    name: '',
    hostName: '',
    serviceName: '',
    title: col.title,
    sub: col.sub,
    foot: 'vide',
    x: PAD + i * (w + COL_GAP),
    y: TOP,
    w,
    h: BOX_H,
    state: '',
    hint: `${col.title} · pas encore relié`,
    barred: false,
    outside: false,
    ghost: true,
    places: '',
    bar: 0,
    barMax: BAR_MAX,
  }))
  const edges: GraphEdge[] = []
  for (let i = 0; i < nodes.length - 1; i++) {
    const a = nodes[i]
    const b = nodes[i + 1]
    edges.push({
      key: `ge:${i}`,
      from: a.key,
      to: b.key,
      d: curve(a.x + a.w, a.y + BOX_H / 2, b.x, b.y + BOX_H / 2),
      hint: 'Lien à créer',
      width: 1.5,
      bad: false,
      failover: false,
      ghost: true,
      barred: false,
    })
  }
  return {
    width: PAD * 2 + cols.length * w + (cols.length - 1) * COL_GAP,
    height: TOP + BOX_H + 28,
    nodes,
    edges,
    labels: cols.map((col, i) => ({ text: col.title, x: PAD + i * (w + COL_GAP) })),
    frame: null,
    emptyShape: true,
    incidentClear: false,
    summary: 'Aucun hôte. Le chemin attend une clé, le profil auto, un service et un hôte.',
  }
}

export function buildLinkGraph(raw: LinkInput): GraphModel {
  const incident = expandIncident(raw)
  if (incident.clear) {
    return { ...EMPTY, incidentClear: true, summary: 'Aucun lien coupé.' }
  }
  const input = expandQuery(incident.input)
  const llm = input.services.filter((s) => s.kind !== 'mcp')
  const liveKeys = input.keys.filter((k) => k.status !== 'revoked')
  if (input.hosts.length === 0 && llm.length === 0 && liveKeys.length === 0 && !input.query && !input.incident) {
    return ghostModel()
  }

  const profiles = input.profiles.filter((p) => p.enabled)
  const showMcp = liveKeys.some((k) => k.tools.length > 0) && input.services.some((s) => s.kind === 'mcp')
  const mcp = showMcp ? input.services.filter((s) => s.kind === 'mcp') : []
  const trial = trialOn(input.trial) ? input.trial : null
  const okProfiles = new Set(profiles.filter((p) => profileOk(p, trial)).map((p) => p.name))

  const served = new Set<string>()
  if (trial) {
    for (const profile of profiles) {
      if (!okProfiles.has(profile.name)) continue
      for (const service of llm) {
        if (profileServes(profile, service)) served.add(service.id)
      }
    }
  }

  type Col = { id: string; title: string; w: number; keys: string[] }
  const columns: Col[] = [
    { id: 'app', title: 'Applications', w: 220, keys: [] },
    { id: 'profile', title: 'Profils', w: 176, keys: [] },
    { id: 'service', title: 'Services LLM', w: 236, keys: [] },
    { id: 'host', title: 'Hôtes GPU', w: 200, keys: [] },
  ]
  if (mcp.length) columns.push({ id: 'mcp', title: 'Outils', w: 156, keys: [] })

  const nodes: GraphNode[] = []
  const byKey = new Map<string, GraphNode>()

  function add(node: GraphNode, col: string) {
    nodes.push(node)
    byKey.set(node.key, node)
    columns.find((c) => c.id === col)?.keys.push(node.key)
  }

  const localProfiles = profiles.filter((p) => p.localOnly)
  for (const key of liveKeys) {
    const last = [...recent(input.refusals, input.now, key)].sort((a, b) => b.at - a.at)[0]
    const ip = last?.kind === 'ip_forbidden' ? last : forKey(input.refusals, key).find((r) => r.kind === 'ip_forbidden')
    const quota = last?.kind === 'client_quota'
    const leaves = profiles.some((p) => keyUses(key, p) && !p.localOnly)
    const cidr = key.cidrs.length ? key.cidrs.join(', ') : 'toutes les IP'
    add({
      key: `a:${key.id}`,
      kind: 'app',
      name: key.label,
      hostName: '',
      serviceName: '',
      title: clip(key.label, 22) || 'application',
      sub: clip(cidr, 26),
      foot: `plafond ${rpmLabel(key.rpm)}${ip ? ' · refus IP' : ''}${quota ? ' · quota' : ''}`,
      x: 0,
      y: 0,
      w: 220,
      h: BOX_H,
      state: ip || quota || key.status === 'suspended' ? 'down' : '',
      hint: [key.label, cidr, `plafond ${rpmLabel(key.rpm)}`, ip ? `refus IP · ${ip.reason || ip.host || ''}`.trim() : ''].filter(Boolean).join(' · '),
      barred: false,
      outside: localProfiles.length > 0 && leaves,
      ghost: false,
      places: rpmLabel(key.rpm),
      bar: 0,
      barMax: BAR_MAX,
    }, 'app')
  }

  for (const profile of profiles) {
    const memberText = profile.allModels ? 'tous les modèles' : (profile.members.slice(0, 2).join(', ') || 'sans membre')
    add({
      key: `p:${profile.name}`,
      kind: 'profile',
      name: profile.name,
      hostName: '',
      serviceName: '',
      title: clip(profile.name, 18),
      sub: clip(memberText, 24),
      foot: [profile.json ? 'JSON' : '', profile.localOnly ? 'local' : '', profile.maxContext > 0 ? `ctx ${profile.maxContext}` : ''].filter(Boolean).join(' · ') || 'promesse ouverte',
      x: 0,
      y: 0,
      w: 176,
      h: BOX_H,
      state: '',
      hint: [profile.name, memberText, profile.localOnly ? 'local uniquement' : ''].filter(Boolean).join(' · '),
      barred: !!trial && !okProfiles.has(profile.name),
      outside: false,
      ghost: false,
      places: '',
      bar: 0,
      barMax: BAR_MAX,
    }, 'profile')
  }

  for (const service of llm) {
    const ratio = service.capacity > 0 ? Math.min(1, Math.max(0, service.active / service.capacity)) : 0
    const issue = probeIssue(service)
    add({
      key: `s:${service.id}`,
      kind: 'service',
      name: service.name,
      hostName: service.host,
      serviceName: service.name,
      title: clip(service.name, 24) || 'service',
      sub: clip(service.stateLabel || service.state || '—', 22),
      foot: issue || `${service.active}/${service.capacity} places`,
      x: 0,
      y: 0,
      w: 236,
      h: BOX_H,
      state: service.state,
      hint: [service.host, service.name, service.stateLabel || service.state, `${service.active}/${service.capacity} places`, issue, service.models.slice(0, 3).join(', ')].filter(Boolean).join(' · '),
      barred: !!trial && !served.has(service.id),
      outside: false,
      ghost: false,
      places: `${service.active}/${service.capacity}`,
      bar: Math.round(BAR_MAX * ratio),
      barMax: BAR_MAX,
    }, 'service')
  }

  const knownHosts = new Set(input.hosts.map((h) => h.name))
  const hostRows = [...input.hosts]
  for (const service of llm) {
    if (service.host && !knownHosts.has(service.host)) {
      knownHosts.add(service.host)
      hostRows.push({ name: service.host, score: '—', gpu: '', agent: 'Absent du relevé' })
    }
  }
  for (const host of hostRows) {
    add({
      key: `h:${host.name}`,
      kind: 'host',
      name: host.name,
      hostName: host.name,
      serviceName: '',
      title: clip(host.name, 22),
      sub: clip(host.agent || 'agent —', 24),
      foot: clip(host.gpu || 'GPU —', 18),
      x: 0,
      y: 0,
      w: 200,
      h: BOX_H,
      state: '',
      hint: [host.name, host.agent, host.gpu ? host.gpu : '', `santé ${host.score}`].filter(Boolean).join(' · '),
      barred: false,
      outside: false,
      ghost: false,
      places: host.score,
      bar: 0,
      barMax: BAR_MAX,
    }, 'host')
  }

  for (const service of mcp) {
    add({
      key: `m:${service.id}`,
      kind: 'mcp',
      name: service.name,
      hostName: service.host,
      serviceName: service.name,
      title: clip(service.name, 16),
      sub: 'outil',
      foot: clip(service.host, 16),
      x: 0,
      y: 0,
      w: 156,
      h: BOX_H,
      state: service.state,
      hint: `${service.name} · outil MCP`,
      barred: false,
      outside: false,
      ghost: false,
      places: '',
      bar: 0,
      barMax: BAR_MAX,
    }, 'mcp')
  }

  let x = PAD
  const labels: { text: string; x: number }[] = []
  let maxBottom = TOP
  for (const col of columns) {
    labels.push({ text: col.title, x })
    col.keys.forEach((key, index) => {
      const node = byKey.get(key)
      if (!node) return
      node.x = x
      node.y = TOP + index * (BOX_H + GAP)
      node.w = col.w
      maxBottom = Math.max(maxBottom, node.y + BOX_H)
    })
    x += col.w + COL_GAP
  }

  const edges: GraphEdge[] = []
  function center(node: GraphNode) {
    return { x: node.x, right: node.x + node.w, y: node.y + BOX_H / 2 }
  }

  for (const key of liveKeys) {
    const from = byKey.get(`a:${key.id}`)
    if (!from) continue
    const ip = recent(input.refusals, input.now, key).find((r) => r.kind === 'ip_forbidden')
    const quota = recent(input.refusals, input.now, key).find((r) => r.kind === 'client_quota')
    for (const profile of profiles) {
      if (!keyUses(key, profile)) continue
      const to = byKey.get(`p:${profile.name}`)
      if (!to) continue
      const issue = ip ? 'IP hors CIDR' : quota ? 'quota atteint' : key.status === 'suspended' ? 'clé suspendue' : ''
      const a = center(from)
      const b = center(to)
      edges.push({
        key: `e:${from.key}>${to.key}`,
        from: from.key,
        to: to.key,
        d: curve(a.right, a.y, b.x, b.y),
        hint: [from.name, '→', profile.name, `plafond ${rpmLabel(key.rpm)}`, issue].filter(Boolean).join(' · '),
        width: 1.6,
        bad: !!issue,
        failover: false,
        ghost: false,
        barred: from.barred || to.barred,
      })
    }
    if (showMcp && key.tools.length) {
      for (const service of mcp) {
        const to = byKey.get(`m:${service.id}`)
        if (!to || !from) continue
        const a = center(from)
        const b = center(to)
        edges.push({
          key: `e:${from.key}>${to.key}`,
          from: from.key,
          to: to.key,
          d: curve(a.right, a.y, b.x, b.y),
          hint: `${key.label} → outil ${service.name}`,
          width: 1.2,
          bad: false,
          failover: false,
          ghost: false,
          barred: false,
        })
      }
    }
  }

  for (const profile of profiles) {
    const from = byKey.get(`p:${profile.name}`)
    if (!from) continue
    for (const service of llm) {
      if (!profileServes(profile, service)) continue
      const to = byKey.get(`s:${service.id}`)
      if (!to) continue
      const issue = probeIssue(service)
      const load = heat(service, input.refusals, input.now)
      const a = center(from)
      const b = center(to)
      edges.push({
        key: `e:${from.key}>${to.key}`,
        from: from.key,
        to: to.key,
        d: curve(a.right, a.y, b.x, b.y),
        hint: [profile.name, '→', service.name, `${service.active}/${service.capacity} places`, issue].filter(Boolean).join(' · '),
        width: Math.min(5.5, 1.4 + load * 0.45),
        bad: !!issue,
        warn: service.state === 'drain',
        failover: false,
        ghost: false,
        barred: from.barred || to.barred,
      })
    }
  }

  for (const service of llm) {
    const from = byKey.get(`s:${service.id}`)
    const to = service.host ? byKey.get(`h:${service.host}`) : undefined
    if (!from || !to) continue
    const issue = probeIssue(service)
    const load = heat(service, input.refusals, input.now)
    const a = center(from)
    const b = center(to)
    edges.push({
      key: `e:${from.key}>${to.key}`,
      from: from.key,
      to: to.key,
      d: curve(a.right, a.y, b.x, b.y),
      hint: [service.name, '→', service.host, `${service.active}/${service.capacity} places`, issue].filter(Boolean).join(' · '),
      width: Math.min(5.5, 1.5 + load * 0.55),
      bad: !!issue,
      warn: service.state === 'drain',
      failover: false,
      ghost: false,
      barred: from.barred,
    })
    if (trial && from.barred) to.barred = true
  }

  const serviceRight = Math.max(...llm.map((s) => byKey.get(`s:${s.id}`)?.x || 0).concat(0))
  const serviceW = 236
  for (const hop of input.failovers) {
    const chosen = byKey.get(`s:${hop.chosenId}`)
    if (!chosen) continue
    for (const skippedId of hop.skippedIds) {
      const skipped = byKey.get(`s:${skippedId}`)
      if (!skipped || skipped.key === chosen.key) continue
      const y1 = skipped.y + BOX_H / 2
      const y2 = chosen.y + BOX_H / 2
      edges.push({
        key: `f:${skippedId}>${hop.chosenId}`,
        from: skipped.key,
        to: chosen.key,
        d: sideCurve(serviceRight + serviceW, y1, y2),
        hint: `Bascule avant le premier token · ${hop.model || 'modèle'} · ${hop.host || ''}`.trim(),
        width: 2.2,
        bad: false,
        failover: true,
        ghost: false,
        barred: false,
      })
    }
  }

  let frame: GraphModel['frame'] = null
  if (localProfiles.length) {
    const hosts = nodes.filter((n) => n.kind === 'host')
    if (hosts.length) {
      const minY = Math.min(...hosts.map((n) => n.y))
      const maxY = Math.max(...hosts.map((n) => n.y + n.h))
      const hx = hosts[0].x
      frame = { x: hx - 10, y: minY - 16, w: hosts[0].w + 20, h: maxY - minY + 28, label: 'local uniquement' }
    }
  }

  const height = Math.max(160, maxBottom + 28)
  const width = Math.max(PAD + 40, x - COL_GAP + PAD + (input.failovers.length ? 70 : 0))
  const summary = [
    `${liveKeys.length} application${liveKeys.length > 1 ? 's' : ''}`,
    `${profiles.length} profil${profiles.length > 1 ? 's' : ''}`,
    `${llm.length} service${llm.length > 1 ? 's' : ''}`,
    `${hostRows.length} hôte${hostRows.length > 1 ? 's' : ''}`,
    trial ? 'essai sans trafic' : '',
    input.incident ? 'incident' : '',
  ].filter(Boolean).join(' · ')

  return {
    width,
    height,
    nodes,
    edges,
    labels,
    frame,
    emptyShape: false,
    incidentClear: false,
    summary: summary || 'Aucun lien à dessiner.',
  }
}

export function connectedKeys(pin: string, edges: GraphEdge[]) {
  const set = new Set<string>()
  if (!pin) return set
  set.add(pin)
  const outOf = (key: string) => edges.filter((edge) => edge.from === key && !edge.failover)
  const into = (key: string) => edges.filter((edge) => edge.to === key && !edge.failover)

  function addEdge(edge: GraphEdge) {
    set.add(edge.key)
    set.add(edge.from)
    set.add(edge.to)
  }

  if (pin.startsWith('a:') || pin.startsWith('g:')) {
    const queue = [pin]
    while (queue.length) {
      const cur = queue.shift()!
      for (const edge of outOf(cur)) {
        addEdge(edge)
        if (!edge.to.startsWith('a:')) queue.push(edge.to)
      }
    }
  } else if (pin.startsWith('p:')) {
    for (const edge of into(pin)) addEdge(edge)
    for (const edge of outOf(pin)) {
      addEdge(edge)
      for (const next of outOf(edge.to)) addEdge(next)
    }
  } else if (pin.startsWith('s:') || pin.startsWith('m:')) {
    for (const edge of outOf(pin)) addEdge(edge)
    for (const edge of into(pin)) {
      addEdge(edge)
      for (const prev of into(edge.from)) addEdge(prev)
    }
    for (const edge of edges) {
      if (!edge.failover) continue
      if (edge.from === pin || edge.to === pin) addEdge(edge)
    }
  } else if (pin.startsWith('h:')) {
    for (const edge of into(pin)) {
      addEdge(edge)
      for (const prev of into(edge.from)) {
        addEdge(prev)
        for (const keyEdge of into(prev.from)) addEdge(keyEdge)
      }
    }
  }
  return set
}
