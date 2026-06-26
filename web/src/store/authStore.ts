import { create } from 'zustand'
import { UserInfo } from '../api/api'

interface AuthState {
  isAuthenticated: boolean
  user: UserInfo | null
  token: string | null
  
  login: (token: string, user: UserInfo) => void
  logout: () => void
  setUser: (user: UserInfo) => void
}

const parseJwtPayload = (token: string): Record<string, unknown> | null => {
  try {
    const parts = token.split('.')
    if (parts.length !== 3) return null

    const payload = parts[1]
      .replace(/-/g, '+')
      .replace(/_/g, '/')

    const padded = payload.padEnd(Math.ceil(payload.length / 4) * 4, '=')
    const decoded = atob(padded)
    return JSON.parse(decoded)
  } catch {
    return null
  }
}

const isTokenExpired = (token: string): boolean => {
  const payload = parseJwtPayload(token)
  if (!payload) return true

  const exp = payload.exp
  if (typeof exp !== 'number') return true

  return exp * 1000 <= Date.now()
}

const removeStoredAuth = () => {
  localStorage.removeItem('token')
  localStorage.removeItem('user')
}

export const useAuthStore = create<AuthState>((set) => ({
  isAuthenticated: false,
  user: null,
  token: null,

  login: (token, user) => {
    localStorage.setItem('token', token)
    localStorage.setItem('user', JSON.stringify(user))
    set({ isAuthenticated: true, token, user })
  },

  logout: () => {
    removeStoredAuth()
    set({ isAuthenticated: false, token: null, user: null })
  },

  setUser: (user) => {
    localStorage.setItem('user', JSON.stringify(user))
    set({ user })
  },
}))

// Инициализация из localStorage с проверкой срока действия JWT.
if (typeof window !== 'undefined') {
  const token = localStorage.getItem('token')
  const userStr = localStorage.getItem('user')

  if (token && userStr && !isTokenExpired(token)) {
    try {
      const user = JSON.parse(userStr) as UserInfo
      useAuthStore.setState({ isAuthenticated: true, token, user })
    } catch {
      removeStoredAuth()
    }
  } else {
    removeStoredAuth()
  }
}
