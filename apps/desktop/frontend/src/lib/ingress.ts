/**
 * Browser URLs for Ingress hosts. Only plain host names become links: no
 * wildcards, no schemes or credentials smuggled in a host, and regex paths
 * (which are not real URLs) fall back to "/".
 */
const HOST = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:\d{1,5})?$/i
const REGEX_CHARS = /[\^$*()[\]{}|\\+?]/

export function hostURL(host: string, path = '/', tls = false): string {
  const h = host.trim()
  if (!h || !HOST.test(h)) return ''
  const p = path.startsWith('/') && !REGEX_CHARS.test(path) ? path : '/'
  return `${tls ? 'https' : 'http'}://${h}${encodeURI(p)}`
}

/** The Hosts cell of the Ingress table ("a,b,a" or "*") as unique host names. */
export function hostsOf(cell: string): string[] {
  return [...new Set(cell.split(',').map((h) => h.trim()).filter((h) => h && h !== '*'))]
}
