import React, { useEffect, useState, useRef } from 'react'
import { OnChangeFn, SortingState } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { CartridgeSortField } from '../api/api'
import { useCartridgeStore } from '../store/cartridgeStore'
import { CartridgeTable } from '../components/CartridgeTable'
import { Modal } from '../components/Modal'
import { RegisterForm } from '../components/RegisterForm'
import { OperationForm } from '../components/OperationForm'
import { HistoryModal, HistoryTransaction } from '../components/HistoryModal'
import { useAuthStore } from '../store/authStore'
import { CARTRIDGE_STATUS, CARTRIDGE_STATUS_META } from '../constants/cartridgeStatus'
import { getCurrentLocale } from '../i18n'
import { formatNumber } from '../utils/format'

const cartridgeSortFieldForColumn = (columnId: string): CartridgeSortField => {
  switch (columnId) {
    case 'id':
    case 'model':
    case 'status':
    case 'totalRefills':
    case 'createdAt':
      return columnId
    default:
      return 'createdAt'
  }
}

export const CartridgesPage: React.FC = () => {
  const { t } = useTranslation()
  const locale = getCurrentLocale()
  const canOperate = useAuthStore(state => state.user?.role !== 'analyst')
  const {
    cartridges,
    totalCount,
    loading,
    error,
    fetchCartridges,
    registerCartridge,
    sendToRefill,
    receiveFromRefill,
    retireCartridge,
    getHistory,
    clearError,
  } = useCartridgeStore()

  const [requestedPage, setPage] = useState(1)
  const [sorting, setSorting] = useState<SortingState>([{ id: 'createdAt', desc: true }])
  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [showRegisterModal, setShowRegisterModal] = useState(false)
  const [showOperationModal, setShowOperationModal] = useState(false)
  const [showHistoryModal, setShowHistoryModal] = useState(false)
  const [selectedCartridgeId, setSelectedCartridgeId] = useState('')
  const [operationType, setOperationType] = useState<'send' | 'receive' | 'retire'>('send')
  const [history, setHistory] = useState<HistoryTransaction[]>([])

  const searchInputRef = useRef<HTMLInputElement>(null)
  const pageSize = 20
  const totalPages = Math.max(1, Math.ceil(totalCount / pageSize))
  const page = Math.min(requestedPage, totalPages)
  if (requestedPage > page) setPage(page)
  const activeSort = sorting[0] ?? { id: 'createdAt', desc: true }
  const sortField = cartridgeSortFieldForColumn(activeSort.id)

  const handleSortingChange: OnChangeFn<SortingState> = updater => {
    setSorting(updater)
    setPage(1)
  }

  // Авто-фокус на поле поиска для сканера штрих-кодов
  useEffect(() => {
    searchInputRef.current?.focus()
  }, [])

  useEffect(() => {
    fetchCartridges(page, pageSize, search, statusFilter, sortField, activeSort.desc)
  }, [page, search, statusFilter, sortField, activeSort.desc, fetchCartridges])

  useEffect(() => {
    if (error) {
      const timer = setTimeout(() => clearError(), 5000)
      return () => clearTimeout(timer)
    }
  }, [error, clearError])

  const handleRegister = async (id: string, model: string) => {
    try {
      await registerCartridge(id, model)
      setShowRegisterModal(false)
    } catch {
      // Ошибка уже обработана в store
    }
  }

  const handleSendToRefill = (id: string) => {
    setSelectedCartridgeId(id)
    setOperationType('send')
    setShowOperationModal(true)
  }

  const handleReceiveFromRefill = (id: string) => {
    setSelectedCartridgeId(id)
    setOperationType('receive')
    setShowOperationModal(true)
  }

  const handleRetire = (id: string) => {
    setSelectedCartridgeId(id)
    setOperationType('retire')
    setShowOperationModal(true)
  }

  const handleOperationSubmit = async (cartridgeId: string, comment: string) => {
    try {
      if (operationType === 'send') {
        await sendToRefill(cartridgeId, comment)
      } else if (operationType === 'receive') {
        await receiveFromRefill(cartridgeId, comment)
      } else {
        await retireCartridge(cartridgeId, comment)
      }
      setShowOperationModal(false)
    } catch {
      // Ошибка уже обработана в store
    }
  }

  const handleViewHistory = async (id: string) => {
    try {
      const data = await getHistory(id)
      setHistory(data.transactions || [])
      setSelectedCartridgeId(id)
      setShowHistoryModal(true)
    } catch (err) {
      console.error('Ошибка при загрузке истории:', err)
    }
  }

  return (
    <div className="px-4 py-6 sm:px-0">
      <div className="flex justify-between items-center mb-6">
        <h2 className="text-2xl font-bold text-gray-900">{t('cartridges.title')}</h2>
        <button
          onClick={() => setShowRegisterModal(true)}
          disabled={!canOperate}
          className="px-4 py-2 bg-blue-600 text-white rounded-md hover:bg-blue-700 font-medium disabled:cursor-not-allowed disabled:opacity-50"
        >
          {t('cartridges.registerButton')}
        </button>
      </div>

      {error && (
        <div className="mb-4 p-4 bg-red-50 border border-red-200 rounded-md">
          <p className="text-red-800">{error}</p>
        </div>
      )}

      <div className="bg-white shadow rounded-lg">
        <div className="p-4 border-b space-y-4">
          <div className="flex flex-col sm:flex-row sm:items-center sm:space-x-4 space-y-2 sm:space-y-0">
            <input
              ref={searchInputRef}
              type="text"
              placeholder={t('cartridges.searchPlaceholder')}
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
              className="flex-1 px-3 py-2 border border-gray-300 rounded-md focus:outline-none focus:ring-2 focus:ring-blue-500"
              onKeyDown={(e) => {
                // Поддержка Ctrl+K для фокуса
                if (e.ctrlKey && e.key === 'k') {
                  e.preventDefault()
                  searchInputRef.current?.focus()
                }
              }}
            />
            <select
              value={statusFilter}
              onChange={(e) => {
                setStatusFilter(e.target.value)
                setPage(1)
              }}
              className="px-3 py-2 border border-gray-300 rounded-md focus:outline-none focus:ring-2 focus:ring-blue-500"
            >
              <option value="">{t('cartridges.allStatuses')}</option>
              <option value={CARTRIDGE_STATUS.IN_USE}>{t(CARTRIDGE_STATUS_META[CARTRIDGE_STATUS.IN_USE].labelKey)}</option>
              <option value={CARTRIDGE_STATUS.REFILLING}>{t(CARTRIDGE_STATUS_META[CARTRIDGE_STATUS.REFILLING].labelKey)}</option>
              <option value={CARTRIDGE_STATUS.RETIRED}>{t(CARTRIDGE_STATUS_META[CARTRIDGE_STATUS.RETIRED].labelKey)}</option>
            </select>
          </div>
        </div>

        {loading ? (
          <div className="p-8 text-center">
            <div className="inline-block animate-spin rounded-full h-8 w-8 border-b-2 border-blue-600"></div>
          </div>
        ) : (
          <CartridgeTable
            cartridges={cartridges}
            sorting={sorting}
            onSortingChange={handleSortingChange}
            canOperate={canOperate}
            onSendToRefill={handleSendToRefill}
            onReceiveFromRefill={handleReceiveFromRefill}
            onRetire={handleRetire}
            onViewHistory={handleViewHistory}
          />
        )}

        <div className="p-4 border-t flex justify-between items-center">
          <p className="text-sm text-gray-600">
            {t('cartridges.shownOf', {
              shown: formatNumber(cartridges.length, locale),
              total: formatNumber(totalCount, locale),
            })}
          </p>
          <div className="flex space-x-2">
            <button
              onClick={() => setPage(Math.max(1, page - 1))}
              disabled={page === 1}
              className="px-3 py-1 border border-gray-300 rounded-md disabled:opacity-50 hover:bg-gray-50"
            >
              {t('cartridges.prevPage')}
            </button>
            <span className="px-3 py-1 text-gray-600">
              {t('cartridges.pageOf', {
                page: formatNumber(page, locale),
                total: formatNumber(totalPages || 1, locale),
              })}
            </span>
            <button
              onClick={() => setPage(Math.min(totalPages, page + 1))}
              disabled={page >= totalPages}
              className="px-3 py-1 border border-gray-300 rounded-md disabled:opacity-50 hover:bg-gray-50"
            >
              {t('cartridges.nextPage')}
            </button>
          </div>
        </div>
      </div>

      <Modal
        isOpen={showRegisterModal}
        onClose={() => setShowRegisterModal(false)}
        title={t('cartridges.modalRegisterTitle')}
      >
        <RegisterForm
          onSubmit={handleRegister}
          onCancel={() => setShowRegisterModal(false)}
          disabled={!canOperate}
        />
      </Modal>

      <Modal
        isOpen={showOperationModal}
        onClose={() => setShowOperationModal(false)}
        title={
          operationType === 'send' ? t('cartridges.modalSendTitle') :
          operationType === 'receive' ? t('cartridges.modalReceiveTitle') :
          t('cartridges.modalRetireTitle')
        }
      >
        <OperationForm
          cartridgeId={selectedCartridgeId}
          operationType={operationType}
          onSubmit={handleOperationSubmit}
          onCancel={() => setShowOperationModal(false)}
          disabled={!canOperate}
        />
      </Modal>

      {showHistoryModal && (
        <HistoryModal
          cartridgeId={selectedCartridgeId}
          transactions={history}
          onClose={() => setShowHistoryModal(false)}
        />
      )}
    </div>
  )
}
