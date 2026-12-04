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

const removeStoredAuth = () => {
  localStorage.removeItem('token')
  localStorage.removeItem('user')
}

export const useAuthStore = create<AuthState>((set) => ({
  isAuthenticated: false,
  user: null,
  token: null,

  login: (_token, user) => {
    localStorage.setItem('user', JSON.stringify(user))
    set({ isAuthenticated: true, token: null, user })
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

// Legacy JWT storage is intentionally not trusted. Session validity is verified by /auth/me.
