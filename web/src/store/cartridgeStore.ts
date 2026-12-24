import { create } from 'zustand'
import {
  Cartridge,
  CartridgeSortField,
  cartridgeApi,
  operationApi,
  analyticsApi,
  getApiErrorMessage,
} from '../api/api'
import i18n from '../i18n'

let latestCartridgeListRequest = 0
let cartridgeListRequestController: AbortController | undefined

export interface Toast {
  id: string
  message: string
  type: 'success' | 'error' | 'info'
}

interface CartridgeListQuery {
  page: number
  pageSize: number
  search: string
  status: string
  sortField: CartridgeSortField
  sortDesc: boolean
}

interface CartridgeState {
  // Картриджи
  cartridges: Cartridge[]
  totalCount: number
  loading: boolean
  error: string | null
  listQuery: CartridgeListQuery

  // Уведомления
  toasts: Toast[]

  // Статистика
  globalStats: {
    totalCartridges: number
    inUse: number
    refilling: number
    retired: number
    totalRefillsAllTime: number
  } | null

  // Действия
  fetchCartridges: (
    page: number,
    pageSize: number,
    search: string,
    status: string,
    sortField?: CartridgeSortField,
    sortDesc?: boolean
  ) => Promise<void>
  getCartridge: (id: string) => Promise<Cartridge>
  registerCartridge: (id: string, model: string) => Promise<Cartridge>
  sendToRefill: (cartridgeId: string, comment: string) => Promise<Cartridge>
  receiveFromRefill: (cartridgeId: string, comment: string) => Promise<Cartridge>
  retireCartridge: (cartridgeId: string, comment: string) => Promise<Cartridge>
  getHistory: (cartridgeId: string) => Promise<any>
  fetchGlobalStats: () => Promise<void>
  
  // Уведомления
  addToast: (message: string, type: Toast['type']) => void
  removeToast: (id: string) => void
  clearError: () => void
}

const refreshCurrentCartridgeList = (get: () => CartridgeState) => {
  const { page, pageSize, search, status, sortField, sortDesc } = get().listQuery
  return get().fetchCartridges(page, pageSize, search, status, sortField, sortDesc)
}

export const useCartridgeStore = create<CartridgeState>((set, get) => ({
  cartridges: [],
  totalCount: 0,
  loading: false,
  error: null,
  listQuery: {
    page: 1,
    pageSize: 50,
    search: '',
    status: '',
    sortField: 'createdAt',
    sortDesc: true,
  },
  toasts: [],
  globalStats: null,

  // Добавление уведомления
  addToast: (message, type) => {
    const id = Math.random().toString(36).substring(2, 9)
    const toast: Toast = { id, message, type }
    set(state => ({ toasts: [...state.toasts, toast] }))
    // Автоматическое удаление через 5 секунд
    setTimeout(() => {
      get().removeToast(id)
    }, 5000)
  },

  // Удаление уведомления
  removeToast: (id) => {
    set(state => ({ toasts: state.toasts.filter(t => t.id !== id) }))
  },

  fetchCartridges: async (page, pageSize, search, status, sortField = 'createdAt', sortDesc = true) => {
    const requestId = ++latestCartridgeListRequest
    cartridgeListRequestController?.abort()
    const controller = new AbortController()
    cartridgeListRequestController = controller
    set({
      loading: true,
      error: null,
      listQuery: { page, pageSize, search, status, sortField, sortDesc },
    })
    try {
      const data = await cartridgeApi.list(page, pageSize, search, status, sortField, sortDesc, controller.signal)
      if (requestId !== latestCartridgeListRequest) return
      cartridgeListRequestController = undefined
      set({ cartridges: data.cartridges, totalCount: data.totalCount, loading: false })
    } catch (err: unknown) {
      if (requestId !== latestCartridgeListRequest) return
      cartridgeListRequestController = undefined
      const message = getApiErrorMessage(err, i18n.t('errors.fetchCartridges'))
      set({ error: message, loading: false })
      get().addToast(message, 'error')
    }
  },

  getCartridge: async (id) => {
    return await cartridgeApi.get(id)
  },

  registerCartridge: async (id, model) => {
    set({ loading: true, error: null })
    try {
      const cartridge = await cartridgeApi.register(id, model)
      set({ loading: false })
      get().addToast(i18n.t('toasts.cartridgeRegistered', { id }), 'success')
      // Обновляем список
      refreshCurrentCartridgeList(get)
      return cartridge
    } catch (err: unknown) {
      const message = getApiErrorMessage(err, i18n.t('errors.registerCartridge'))
      set({ error: message, loading: false })
      get().addToast(message, 'error')
      throw err
    }
  },

  sendToRefill: async (cartridgeId, comment) => {
    set({ loading: true, error: null })
    try {
      const cartridge = await operationApi.sendToRefill(cartridgeId, comment)
      set({ loading: false })
      get().addToast(i18n.t('toasts.sentToRefill', { id: cartridgeId }), 'success')
      refreshCurrentCartridgeList(get)
      return cartridge
    } catch (err: unknown) {
      const message = getApiErrorMessage(err, i18n.t('errors.sendToRefill'))
      set({ error: message, loading: false })
      get().addToast(message, 'error')
      throw err
    }
  },

  receiveFromRefill: async (cartridgeId, comment) => {
    set({ loading: true, error: null })
    try {
      const cartridge = await operationApi.receiveFromRefill(cartridgeId, comment)
      set({ loading: false })
      get().addToast(
        i18n.t('toasts.receivedFromRefill', { id: cartridgeId, count: cartridge.totalRefills }),
        'success'
      )
      refreshCurrentCartridgeList(get)
      return cartridge
    } catch (err: unknown) {
      const message = getApiErrorMessage(err, i18n.t('errors.receiveFromRefill'))
      set({ error: message, loading: false })
      get().addToast(message, 'error')
      throw err
    }
  },

  retireCartridge: async (cartridgeId, comment) => {
    set({ loading: true, error: null })
    try {
      const cartridge = await operationApi.retire(cartridgeId, comment)
      set({ loading: false })
      get().addToast(i18n.t('toasts.cartridgeRetired', { id: cartridgeId }), 'success')
      await Promise.all([
        refreshCurrentCartridgeList(get),
        get().fetchGlobalStats(),
      ])
      return cartridge
    } catch (err: unknown) {
      const message = getApiErrorMessage(err, i18n.t('errors.retireCartridge'))
      set({ error: message, loading: false })
      get().addToast(message, 'error')
      throw err
    }
  },

  getHistory: async (cartridgeId) => {
    return await operationApi.getHistory(cartridgeId)
  },

  fetchGlobalStats: async () => {
    try {
      const stats = await analyticsApi.getGlobalStats()
      set({ globalStats: stats })
    } catch (err: any) {
      console.error('Ошибка при загрузке статистики:', err)
    }
  },

  clearError: () => set({ error: null }),
}))
