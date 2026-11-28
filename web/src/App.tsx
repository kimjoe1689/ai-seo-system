import { Navigate, Route, Routes } from 'react-router-dom'

import { Layout } from '@/components/layout'
import { useAuth } from '@/lib/auth'
import { SiteProvider } from '@/lib/site-context'
import Articles from '@/pages/Articles'
import Dashboard from '@/pages/Dashboard'
import Keywords from '@/pages/Keywords'
import Login from '@/pages/Login'
import Settings from '@/pages/Settings'
import Sites from '@/pages/Sites'

function Protected() {
  const { token } = useAuth()
  if (!token) return <Navigate to="/login" replace />
  return (
    <SiteProvider>
      <Layout />
    </SiteProvider>
  )
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route element={<Protected />}>
        <Route index element={<Dashboard />} />
        <Route path="sites" element={<Sites />} />
        <Route path="keywords" element={<Keywords />} />
        <Route path="articles" element={<Articles />} />
        <Route path="settings" element={<Settings />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
