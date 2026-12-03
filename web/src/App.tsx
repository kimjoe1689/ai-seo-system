import type { ReactNode } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import { Loader2 } from 'lucide-react'

import { Layout } from '@/components/layout'
import { useAuth } from '@/lib/auth'
import { SiteProvider } from '@/lib/site-context'
import Articles from '@/pages/Articles'
import Blueprints from '@/pages/Blueprints'
import Dashboard from '@/pages/Dashboard'
import Keywords from '@/pages/Keywords'
import Login from '@/pages/Login'
import Settings from '@/pages/Settings'
import Sites from '@/pages/Sites'

function AuthBoot({ children }: { children: ReactNode }) {
  const { status } = useAuth()
  if (status === 'loading') {
    return (
      <div className="flex min-h-screen items-center justify-center text-muted-foreground">
        <Loader2 className="h-6 w-6 animate-spin" />
      </div>
    )
  }
  return <>{children}</>
}

function Protected() {
  const { status } = useAuth()
  if (status !== 'authenticated') return <Navigate to="/login" replace />
  return (
    <SiteProvider>
      <Layout />
    </SiteProvider>
  )
}

export default function App() {
  return (
    <AuthBoot>
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route element={<Protected />}>
          <Route index element={<Dashboard />} />
          <Route path="sites" element={<Sites />} />
          <Route path="blueprints" element={<Blueprints />} />
          <Route path="keywords" element={<Keywords />} />
          <Route path="articles" element={<Articles />} />
          <Route path="settings" element={<Settings />} />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </AuthBoot>
  )
}
