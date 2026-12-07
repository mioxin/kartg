import { create } from 'zustand'
import { UserInfo } from '../api/api'

interface AuthState {
  isAuthenticated: boolean
  sessionReady: boolean
  sessionRevision: number
  user: UserInfo | null
  token: string | null
  
  login: (token: string, user: UserInfo) => void
  logout: () => void
  setUser: (user: UserInfo) => void
  restoreSession: (user: UserInfo, expectedRevision: number) => void
  finishSessionCheck: (expectedRevision: number) => void
}

const removeStoredAuth = () => {
  localStorage.removeItem('token')
  localStorage.removeItem('user')
}

export const useAuthStore = create<AuthState>((set) => ({
  isAuthenticated: false,
  sessionReady: false,
  sessionRevision: 0,
  user: null,
  token: null,

  login: (_token, user) => {
    localStorage.setItem('user', JSON.stringify(user))
    set((state) => ({
      isAuthenticated: true,
      sessionReady: true,
      sessionRevision: state.sessionRevision + 1,
      token: null,
      user,
    }))
  },

  logout: () => {
    removeStoredAuth()
    set((state) => ({
      isAuthenticated: false,
      sessionReady: true,
      sessionRevision: state.sessionRevision + 1,
      token: null,
      user: null,
    }))
  },

  setUser: (user) => {
    localStorage.setItem('user', JSON.stringify(user))
    set({ user })
  },

  restoreSession: (user, expectedRevision) => {
    set((state) => state.sessionRevision === expectedRevision
      ? { isAuthenticated: true, sessionReady: true, token: null, user }
      : state)
  },

  finishSessionCheck: (expectedRevision) => {
    set((state) => state.sessionRevision === expectedRevision
      ? { sessionReady: true }
      : state)
  },
}))

// Legacy JWT storage is intentionally not trusted. Session validity is verified by /auth/me.
