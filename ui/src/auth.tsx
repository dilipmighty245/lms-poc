import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ApiError, refreshSession, request, setToken, type Me } from './api'

type AuthState = {
  me: Me | null
  loading: boolean
  login: (email: string, password: string) => Promise<void>
  logout: () => Promise<void>
  reloadMe: () => Promise<void>
  can: (perm: string) => boolean
}

const Ctx = createContext<AuthState | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [me, setMe] = useState<Me | null>(null)
  const [loading, setLoading] = useState(true)
  const qc = useQueryClient()

  const loadMe = useCallback(async () => setMe(await request('getMe')), [])

  useEffect(() => {
    ;(async () => {
      if (await refreshSession()) await loadMe().catch(() => setMe(null))
      setLoading(false)
    })()
    const out = () => { setToken(null); setMe(null); qc.clear() }
    window.addEventListener('lms:signed-out', out)
    return () => window.removeEventListener('lms:signed-out', out)
  }, [loadMe, qc])

  const login = async (email: string, password: string) => {
    try {
      const s = await request('login', { body: { Email: email, Password: password } })
      setToken(s.accessToken)
    } catch (e) {
      throw e instanceof ApiError ? e : new Error('Could not reach the server')
    }
    qc.clear()
    await loadMe()
  }

  const logout = async () => {
    await request('logout').catch(() => undefined)
    setToken(null)
    setMe(null)
    qc.clear()
  }

  // Hiding controls is convenience only; the server enforces every permission.
  const can = (perm: string) => !!me?.permissions.some(p => p === perm || p === perm + ':self')

  return <Ctx.Provider value={{ me, loading, login, logout, can, reloadMe: loadMe }}>{children}</Ctx.Provider>
}

export function useAuth() {
  const v = useContext(Ctx)
  if (!v) throw new Error('useAuth outside AuthProvider')
  return v
}
