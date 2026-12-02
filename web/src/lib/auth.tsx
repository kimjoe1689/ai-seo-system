import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'

import { api, tokenStore } from '@/lib/api'

interface AuthState {
  token: string | null
  username: string | null
  login: (username: string, password: string) => Promise<void>
  /** Clears the local session only (used when the server already rejected the token). */
  logout: () => void
  /** User-initiated sign out: revokes the token on the server, then clears the local session. */
  signOut: () => Promise<void>
}

const AuthContext = createContext<AuthState | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient()
  const [token, setToken] = useState<string | null>(tokenStore.get())
  const [username, setUsername] = useState<string | null>(localStorage.getItem('aiseo_user'))

  const logout = useCallback(() => {
    tokenStore.clear()
    localStorage.removeItem('aiseo_user')
    setToken(null)
    setUsername(null)
    qc.clear()
  }, [qc])

  useEffect(() => {
    window.addEventListener('aiseo:unauthorized', logout)
    return () => window.removeEventListener('aiseo:unauthorized', logout)
  }, [logout])

  const login = useCallback(async (u: string, p: string) => {
    const res = await api.post<{ token: string; user: { username: string } }>('/auth/login', {
      username: u,
      password: p,
    })
    tokenStore.set(res.token)
    localStorage.setItem('aiseo_user', res.user.username)
    setToken(res.token)
    setUsername(res.user.username)
  }, [])

  const signOut = useCallback(async () => {
    try {
      await api.post('/auth/logout')
    } catch {
      // Still clear the local session even if the server is unreachable.
    }
    logout()
  }, [logout])

  const value = useMemo(
    () => ({ token, username, login, logout, signOut }),
    [token, username, login, logout, signOut],
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider')
  return ctx
}
