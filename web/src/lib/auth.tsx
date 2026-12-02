import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'

import { api, ApiError } from '@/lib/api'

type AuthStatus = 'loading' | 'authenticated' | 'anonymous'

interface AuthState {
  status: AuthStatus
  username: string | null
  login: (username: string, password: string) => Promise<void>
  /** Clears the local session only (used when the server already rejected the cookie). */
  logout: () => void
  /** User-initiated sign out: revokes the token on the server, then clears the local session. */
  signOut: () => Promise<void>
}

const AuthContext = createContext<AuthState | null>(null)

const USER_KEY = 'aiseo_user'

export function AuthProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient()
  const [status, setStatus] = useState<AuthStatus>('loading')
  const [username, setUsername] = useState<string | null>(null)

  const logout = useCallback(() => {
    localStorage.removeItem(USER_KEY)
    setUsername(null)
    setStatus('anonymous')
    qc.clear()
  }, [qc])

  useEffect(() => {
    window.addEventListener('aiseo:unauthorized', logout)
    return () => window.removeEventListener('aiseo:unauthorized', logout)
  }, [logout])

  // Refresh must validate the HttpOnly cookie via the backend — never trust a cached username alone.
  useEffect(() => {
    let cancelled = false
    ;(async () => {
      try {
        const me = await api.get<{ id: number; username: string }>('/auth/me')
        if (cancelled) return
        localStorage.setItem(USER_KEY, me.username)
        setUsername(me.username)
        setStatus('authenticated')
      } catch (err) {
        if (cancelled) return
        localStorage.removeItem(USER_KEY)
        setUsername(null)
        setStatus('anonymous')
        if (!(err instanceof ApiError && err.status === 401)) {
          // Network / 5xx: still treat as logged out for the console gate.
          console.warn('auth bootstrap failed', err)
        }
      }
    })()
    return () => {
      cancelled = true
    }
  }, [])

  const login = useCallback(async (u: string, p: string) => {
    const res = await api.post<{ user: { username: string } }>('/auth/login', {
      username: u,
      password: p,
    })
    localStorage.setItem(USER_KEY, res.user.username)
    setUsername(res.user.username)
    setStatus('authenticated')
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
    () => ({ status, username, login, logout, signOut }),
    [status, username, login, logout, signOut],
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider')
  return ctx
}
