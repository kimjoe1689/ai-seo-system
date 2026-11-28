import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'
import type { Site } from '@/lib/types'

const KEY = 'aiseo_site_id'

interface SiteState {
  sites: Site[]
  isLoading: boolean
  /** 0 = all sites */
  siteId: number
  site: Site | undefined
  setSiteId: (id: number) => void
}

const SiteContext = createContext<SiteState | null>(null)

export function SiteProvider({ children }: { children: ReactNode }) {
  const [siteId, setSiteIdState] = useState<number>(Number(localStorage.getItem(KEY) ?? 0) || 0)
  const { data, isLoading } = useQuery({
    queryKey: ['sites'],
    queryFn: () => api.get<{ items: Site[] }>('/sites'),
  })
  const sites = useMemo(() => data?.items ?? [], [data])

  // Forget a selected site that no longer exists.
  useEffect(() => {
    if (siteId && data && !sites.some((s) => s.id === siteId)) {
      setSiteIdState(0)
      localStorage.removeItem(KEY)
    }
  }, [siteId, data, sites])

  const value = useMemo<SiteState>(
    () => ({
      sites,
      isLoading,
      siteId,
      site: sites.find((s) => s.id === siteId),
      setSiteId: (id: number) => {
        setSiteIdState(id)
        localStorage.setItem(KEY, String(id))
      },
    }),
    [sites, isLoading, siteId],
  )
  return <SiteContext.Provider value={value}>{children}</SiteContext.Provider>
}

export function useSites() {
  const ctx = useContext(SiteContext)
  if (!ctx) throw new Error('useSites must be used inside SiteProvider')
  return ctx
}
