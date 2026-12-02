import { isIPv6, isPrivateOrLocalIP } from './ddns.js'

export function isValidIPv4(value) {
  const s = String(value || '').trim()
  if (!/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) return false
  return s.split('.').every((part) => {
    if (part.length > 1 && part.startsWith('0')) return false
    const n = Number(part)
    return n >= 0 && n <= 255
  })
}

export function isValidIPv6(value) {
  const s = String(value || '').trim()
  if (!s || !s.includes(':') || /[\s/?#[\]]/.test(s)) return false
  try {
    const parsed = new URL(`http://[${s}]`)
    return parsed.hostname.startsWith('[') && parsed.hostname.endsWith(']')
  } catch {
    return false
  }
}

export function stripRecordZoneSuffix(fullName, zoneName) {
  const name = String(fullName || '').trim().replace(/\.$/, '').toLowerCase()
  const zone = String(zoneName || '').trim().replace(/\.$/, '').toLowerCase()
  if (!name) return ''
  if (zone && name === zone) return '@'
  if (zone && name.endsWith(`.${zone}`)) return name.slice(0, name.length - zone.length - 1)
  return name
}

export function resolveRecordFullName(rawName, zoneName) {
  const name = String(rawName || '').trim().replace(/\.$/, '').toLowerCase()
  const zone = String(zoneName || '').trim().replace(/\.$/, '').toLowerCase()
  if (!name) return ''
  if (name === '@') return zone
  if (!zone) return name
  if (name === zone || name.endsWith(`.${zone}`)) return name
  return `${name}.${zone}`
}

export function validateCloudflareRecordContent(recordType, content) {
  const type = String(recordType || '').trim().toUpperCase()
  const value = String(content || '').trim()
  if (!value) return '请填写指向地址或内容'
  if (type === 'A' && !isValidIPv4(value)) {
    return 'A 记录的指向地址只能填写有效的 IPv4 地址'
  }
  if (type === 'AAAA' && !isValidIPv6(value)) {
    return 'AAAA 记录的指向地址只能填写有效的 IPv6 地址'
  }
  if (type === 'CNAME') {
    const host = value.replace(/\.$/, '').toLowerCase()
    if (!host || isValidIPv4(host) || isValidIPv6(host) || !host.includes('.')) {
      return 'CNAME 记录的内容只能填写有效的目标域名'
    }
  }
  return ''
}

export function buildCloudflareNodeTargets(nodes, recordType) {
  const type = String(recordType || '').trim().toUpperCase()
  if (type === 'TXT') return []

  const results = []
  for (const node of nodes || []) {
    const aliases = node?.ip_aliases && typeof node.ip_aliases === 'object' ? node.ip_aliases : {}
    const mappings = node?.ip_mappings && typeof node.ip_mappings === 'object' ? node.ip_mappings : {}
    const seen = new Set()

    const pushTarget = (raw, note = '') => {
      const value = String(raw || '').trim()
      if (!value || seen.has(value)) return
      seen.add(value)
      const alias = aliases[value] || note
      results.push({
        key: `${node.id}:${value}`,
        nodeId: node.id,
        nodeName: node.name,
        value,
        label: alias ? `${node.name} · ${value}（${alias}）` : `${node.name} · ${value}`,
      })
    }

    if (type === 'A' || type === 'AAAA') {
      const wantV6 = type === 'AAAA'
      const matches = (ip) => {
        if (wantV6) return isValidIPv6(ip) && !isPrivateOrLocalIP(ip)
        return isValidIPv4(ip) && !isPrivateOrLocalIP(ip)
      }
      // Prefer mapped public IPs and observed public IP over client_address (which may be a DDNS domain).
      for (const pubIP of Object.keys(mappings)) {
        if (matches(pubIP)) {
          const localIP = String(mappings[pubIP] || '').trim()
          pushTarget(pubIP, aliases[localIP] || '')
        }
      }
      if (node?.last_observed_ip && matches(node.last_observed_ip)) {
        pushTarget(node.last_observed_ip)
      }
      if (node?.client_address && matches(node.client_address)) {
        pushTarget(node.client_address)
      }
      for (const ip of node?.ip_addresses || []) {
        if (matches(ip)) {
          pushTarget(ip)
        }
      }
    } else if (type === 'CNAME') {
      const addDomain = (raw) => {
        const domain = String(raw || '').trim().replace(/\.$/, '').toLowerCase()
        if (!domain || isValidIPv4(domain) || isIPv6(domain) || !domain.includes('.')) return
        pushTarget(domain)
      }
      addDomain(node?.client_address)
      for (const d of node?.ddns_domains || []) addDomain(d)
      addDomain(node?.ddns_domain)
    }
  }
  return results
}

export function cloudflareContentPlaceholder(recordType) {
  switch (String(recordType || '').trim().toUpperCase()) {
    case 'A':
      return '请输入 IPv4 地址，例如 203.0.113.10'
    case 'AAAA':
      return '请输入 IPv6 地址，例如 2001:db8::1'
    case 'CNAME':
      return '请输入目标域名，例如 target.example.com'
    case 'TXT':
      return '请输入 TXT 记录内容'
    default:
      return ''
  }
}

export function cloudflareTargetPickLabel(recordType) {
  switch (String(recordType || '').trim().toUpperCase()) {
    case 'A':
      return '填入服务器 IPv4：'
    case 'AAAA':
      return '填入服务器 IPv6：'
    case 'CNAME':
      return '填入服务器域名：'
    default:
      return '填入服务器地址：'
  }
}
