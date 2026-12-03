import { NavLink, Outlet } from 'react-router-dom'
import { FileText, Globe, KeyRound, LayoutDashboard, LogOut, Rocket, Settings, Sparkles } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useAuth } from '@/lib/auth'
import { useSites } from '@/lib/site-context'
import { cn } from '@/lib/utils'

const nav = [
  { to: '/', label: 'Dashboard', icon: LayoutDashboard, end: true },
  { to: '/sites', label: 'Sites', icon: Globe },
  { to: '/blueprints', label: 'Blueprints', icon: Rocket },
  { to: '/keywords', label: 'Keywords', icon: KeyRound },
  { to: '/articles', label: 'Articles', icon: FileText },
  { to: '/settings', label: 'Settings', icon: Settings },
]

export function Layout() {
  const { username, signOut } = useAuth()
  const { sites, siteId, setSiteId } = useSites()

  return (
    <div className="flex min-h-screen bg-muted/30">
      <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-r bg-background md:flex">
        <div className="flex h-16 items-center gap-2 border-b px-6 font-semibold">
          <Sparkles className="h-5 w-5 text-indigo-600" />
          AI SEO Console
        </div>
        <nav className="flex-1 space-y-1 p-3">
          {nav.map(({ to, label, icon: Icon, end }) => (
            <NavLink
              key={to}
              to={to}
              end={end}
              className={({ isActive }) =>
                cn(
                  'flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground',
                  isActive && 'bg-accent text-accent-foreground',
                )
              }
            >
              <Icon className="h-4 w-4" />
              {label}
            </NavLink>
          ))}
        </nav>
        <div className="border-t p-3 text-xs text-muted-foreground">Signed in as {username}</div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-10 flex h-16 items-center justify-between gap-4 border-b bg-background px-4 md:px-8">
          <div className="flex items-center gap-3">
            <span className="hidden text-sm text-muted-foreground sm:inline">Site</span>
            <Select value={String(siteId)} onValueChange={(v) => setSiteId(Number(v))}>
              <SelectTrigger className="w-[240px]">
                <SelectValue placeholder="All sites" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="0">All sites</SelectItem>
                {sites.map((s) => (
                  <SelectItem key={s.id} value={String(s.id)}>
                    {s.domain}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <Button variant="ghost" size="sm" onClick={() => void signOut()}>
            <LogOut /> Sign out
          </Button>
        </header>

        {/* compact nav on small screens */}
        <nav className="flex gap-1 overflow-x-auto border-b bg-background px-2 py-2 md:hidden">
          {nav.map(({ to, label, end }) => (
            <NavLink
              key={to}
              to={to}
              end={end}
              className={({ isActive }) =>
                cn('rounded-md px-3 py-1.5 text-sm text-muted-foreground', isActive && 'bg-accent text-accent-foreground')
              }
            >
              {label}
            </NavLink>
          ))}
        </nav>

        <main className="flex-1 p-4 md:p-8">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
