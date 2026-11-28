import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export function formatDateTime(s?: string | null) {
  if (!s) return '-'
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) return '-'
  return d.toLocaleString(undefined, { hour12: false })
}

/** Public URL of a tenant site (local domains use http + the Go server port). */
export function siteURL(domain: string, path = '/') {
  if (/^(localhost|127\.0\.0\.1)$/.test(domain)) {
    const port = import.meta.env.DEV ? '8080' : location.port
    return `http://${domain}${port ? `:${port}` : ''}${path}`
  }
  return `https://${domain}${path}`
}
