/**
 * Sort key for kubelet timestamps (RFC 3339). The fraction has a variable
 * number of digits ("…46.1Z", "…46.12Z"), so it is padded to 9 before the
 * strings are compared.
 */
export function tsKey(ts = ''): string {
  const m = /^(.{19})(?:\.(\d+))?(.*)$/.exec(ts)
  return m ? `${m[1]}.${(m[2] ?? '').padEnd(9, '0')}${m[3]}` : ts
}
