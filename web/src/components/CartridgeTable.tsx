import React, { useMemo } from 'react'
import {
  createColumnHelper,
  flexRender,
  getCoreRowModel,
  OnChangeFn,
  SortingState,
  useReactTable,
} from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { Cartridge } from '../api/api'
import { CARTRIDGE_STATUS, getCartridgeStatusDisplay } from '../constants/cartridgeStatus'
import { getCurrentLocale } from '../i18n'
import { formatDate, formatNumber } from '../utils/format'

const columnHelper = createColumnHelper<Cartridge>()

interface CartridgeTableProps {
  cartridges: Cartridge[]
  sorting: SortingState
  onSortingChange: OnChangeFn<SortingState>
  canOperate: boolean
  onSendToRefill: (id: string) => void
  onReceiveFromRefill: (id: string) => void
  onRetire: (id: string) => void
  onViewHistory: (id: string) => void
}

export const CartridgeTable: React.FC<CartridgeTableProps> = ({
  cartridges,
  sorting,
  onSortingChange,
  canOperate,
  onSendToRefill,
  onReceiveFromRefill,
  onRetire,
  onViewHistory,
}) => {
  const { t } = useTranslation()
  const locale = getCurrentLocale()

  const columns = useMemo(() => [
    columnHelper.accessor('id', {
      header: ({ column }) => (
        <button
          className="flex items-center space-x-1 hover:text-gray-700 font-medium"
          onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
        >
          <span>{t('cartridges.colId')}</span>
          {column.getIsSorted() === 'asc' && <span>↑</span>}
          {column.getIsSorted() === 'desc' && <span>↓</span>}
        </button>
      ),
      cell: info => info.getValue(),
    }),
    columnHelper.accessor('model', {
      header: ({ column }) => (
        <button
          className="flex items-center space-x-1 hover:text-gray-700 font-medium"
          onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
        >
          <span>{t('cartridges.colModel')}</span>
          {column.getIsSorted() === 'asc' && <span>↑</span>}
          {column.getIsSorted() === 'desc' && <span>↓</span>}
        </button>
      ),
      cell: info => info.getValue(),
    }),
    columnHelper.accessor('status', {
      header: ({ column }) => (
        <button
          className="flex items-center space-x-1 hover:text-gray-700 font-medium"
          onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
        >
          <span>{t('cartridges.colStatus')}</span>
          {column.getIsSorted() === 'asc' && <span>↑</span>}
          {column.getIsSorted() === 'desc' && <span>↓</span>}
        </button>
      ),
      cell: info => {
        const display = getCartridgeStatusDisplay(info.getValue(), t)
        return (
          <span className={`px-2 py-1 text-xs font-medium rounded-full ${display.badgeClass}`}>
            {display.label}
          </span>
        )
      },
    }),
    columnHelper.accessor('totalRefills', {
      header: ({ column }) => (
        <button
          className="flex items-center space-x-1 hover:text-gray-700 font-medium"
          onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
        >
          <span>{t('cartridges.colRefills')}</span>
          {column.getIsSorted() === 'asc' && <span>↑</span>}
          {column.getIsSorted() === 'desc' && <span>↓</span>}
        </button>
      ),
      cell: info => formatNumber(info.getValue(), locale),
    }),
    columnHelper.accessor('createdAt', {
      header: ({ column }) => (
        <button
          className="flex items-center space-x-1 hover:text-gray-700 font-medium"
          onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
        >
          <span>{t('cartridges.colRegisteredAt')}</span>
          {column.getIsSorted() === 'asc' && <span>↑</span>}
          {column.getIsSorted() === 'desc' && <span>↓</span>}
        </button>
      ),
      cell: info => formatDate(info.getValue(), locale),
    }),
    columnHelper.display({
      id: 'actions',
      header: t('cartridges.colActions'),
      cell: info => {
        const cartridge = info.row.original
        return (
          <div className="flex space-x-2">
            {cartridge.status !== CARTRIDGE_STATUS.RETIRED && (
              <>
                {cartridge.status !== CARTRIDGE_STATUS.REFILLING && (
                  <button
                    onClick={() => onSendToRefill(cartridge.id)}
                    disabled={!canOperate}
                    className="text-yellow-600 hover:text-yellow-900 text-sm font-medium disabled:cursor-not-allowed disabled:opacity-40"
                    title={t('cartridges.actionSend')}
                  >
                    🔄
                  </button>
                )}
                {cartridge.status === CARTRIDGE_STATUS.REFILLING && (
                  <button
                    onClick={() => onReceiveFromRefill(cartridge.id)}
                    disabled={!canOperate}
                    className="text-green-600 hover:text-green-900 text-sm font-medium disabled:cursor-not-allowed disabled:opacity-40"
                    title={t('cartridges.actionReceive')}
                  >
                    ✅
                  </button>
                )}
                <button
                  onClick={() => onRetire(cartridge.id)}
                  disabled={!canOperate}
                  className="text-red-600 hover:text-red-900 text-sm font-medium disabled:cursor-not-allowed disabled:opacity-40"
                  title={t('cartridges.actionRetire')}
                >
                  🗑️
                </button>
              </>
            )}
            <button
              onClick={() => onViewHistory(cartridge.id)}
              className="text-blue-600 hover:text-blue-900 text-sm font-medium"
              title={t('cartridges.actionHistory')}
            >
              📋
            </button>
          </div>
        )
      },
    }),
  ], [t, locale, canOperate, onSendToRefill, onReceiveFromRefill, onRetire, onViewHistory])

  const table = useReactTable({
    data: cartridges,
    columns,
    state: {
      sorting,
    },
    onSortingChange,
    getCoreRowModel: getCoreRowModel(),
    manualSorting: true,
    enableSortingRemoval: false,
  })

  return (
    <div className="overflow-x-auto">
      <table className="min-w-full divide-y divide-gray-200">
        <thead className="bg-gray-50">
          {table.getHeaderGroups().map(headerGroup => (
            <tr key={headerGroup.id}>
              {headerGroup.headers.map(header => (
                <th
                  key={header.id}
                  className="px-6 py-3 text-left text-xs font-medium text-gray-500 uppercase tracking-wider"
                >
                  {flexRender(header.column.columnDef.header, header.getContext())}
                </th>
              ))}
            </tr>
          ))}
        </thead>
        <tbody className="bg-white divide-y divide-gray-200">
          {table.getRowModel().rows.map(row => (
            <tr key={row.id} className="hover:bg-gray-50">
              {row.getVisibleCells().map(cell => (
                <td key={cell.id} className="px-6 py-4 whitespace-nowrap text-sm text-gray-900">
                  {flexRender(cell.column.columnDef.cell, cell.getContext())}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {cartridges.length === 0 && (
        <div className="text-center py-8 text-gray-500">
          {t('cartridges.emptyTable')}
        </div>
      )}
    </div>
  )
}
