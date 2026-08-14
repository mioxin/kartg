import React, { useMemo, useState } from 'react'
import { useCartridgeStore } from '../store/cartridgeStore'
import { analyticsApi, downloadFile } from '../api/api'
import { buildRetiredChartsByModel } from '../utils/retiredCharts'

// Форматирование даты в YYYY-MM-DD
const formatDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

const getDefaultPeriod = (dates: Date[] = []): { start: string; end: string } => {
  if (dates.length === 0) {
    const today = new Date()
    return {
      start: formatDate(today),
      end: formatDate(today),
    }
  }

  const earliest = new Date(Math.min(...dates.map((date) => date.getTime())))
  const latest = new Date(Math.max(...dates.map((date) => date.getTime())))

  return {
    start: formatDate(earliest),
    end: formatDate(latest),
  }
}

const getEndOfDayISOString = (dateString: string): string => {
  const [year, month, day] = dateString.split('-').map(Number)
  const date = new Date(Date.UTC(year, month - 1, day, 23, 59, 59, 999))
  return date.toISOString()
}

export const AnalyticsPage: React.FC = () => {
  const { cartridges, globalStats, fetchGlobalStats, fetchCartridges } = useCartridgeStore()
  const [refillsStats, setRefillsStats] = useState<{ totalRefills: number; uniqueCartridges: number } | null>(null)
  const [periodStart, setPeriodStart] = useState('')
  const [periodEnd, setPeriodEnd] = useState('')
  const [loading, setLoading] = useState(false)
  const [exporting, setExporting] = useState<'csv' | 'txt' | null>(null)

  const retiredChartsByModel = useMemo(
    () => buildRetiredChartsByModel(cartridges),
    [cartridges]
  )

  const maxYAcrossCharts = useMemo(() => {
    let max = 0
    for (const chart of retiredChartsByModel) {
      for (const bucket of chart.buckets) {
        if (bucket.y > max) max = bucket.y
      }
    }
    return max || 1
  }, [retiredChartsByModel])

  React.useEffect(() => {
    fetchGlobalStats()
    fetchCartridges(1, 1000, '', '')
  }, [fetchGlobalStats, fetchCartridges])

  React.useEffect(() => {
    const dates = cartridges
      .map((cartridge) => new Date(cartridge.createdAt))
      .filter((date) => !Number.isNaN(date.getTime()))

    if (dates.length > 0) {
      const defaultPeriod = getDefaultPeriod(dates)
      setPeriodStart((current) => current || defaultPeriod.start)
      setPeriodEnd((current) => current || defaultPeriod.end)
    }
  }, [cartridges])

  const handleLoadStats = async () => {
    if (!periodStart || !periodEnd) return
    setLoading(true)
    try {
      const stats = await analyticsApi.getRefillsStats(
        new Date(periodStart).toISOString(),
        getEndOfDayISOString(periodEnd)
      )
      
      setRefillsStats({
        totalRefills: stats.totalRefills,
        uniqueCartridges: stats.uniqueCartridges,
      })
    } catch (err) {
      console.error('Ошибка при загрузке статистики:', err)
    } finally {
      setLoading(false)
    }
  }

  const handleExport = async (format: 'csv' | 'txt') => {
    if (!periodStart || !periodEnd) return
    setExporting(format)
    try {
      const blob = await analyticsApi.exportRefillsStats(periodStart, periodEnd, format)
      const filename = `refills_stats_${periodStart}_${periodEnd}.${format}`
      downloadFile(blob, filename)
    } catch (err) {
      console.error('Ошибка при экспорте:', err)
    } finally {
      setExporting(null)
    }
  }

  return (
    <div className="px-4 py-6 sm:px-0">
      <h2 className="text-2xl font-bold text-gray-900 mb-6">Аналитика</h2>

      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-5 gap-6 mb-8">
        <div className="bg-white overflow-hidden shadow rounded-lg">
          <div className="p-5">
            <div className="flex items-center">
              <div className="flex-shrink-0">
                <span className="text-3xl">📦</span>
              </div>
              <div className="ml-5 w-0 flex-1">
                <dl>
                  <dt className="text-sm font-medium text-gray-500 truncate">
                    Всего картриджей
                  </dt>
                  <dd className="text-2xl font-semibold text-gray-900">
                    {globalStats?.totalCartridges ?? 0}
                  </dd>
                </dl>
              </div>
            </div>
          </div>
        </div>

        <div className="bg-white overflow-hidden shadow rounded-lg">
          <div className="p-5">
            <div className="flex items-center">
              <div className="flex-shrink-0">
                <span className="text-3xl">✅</span>
              </div>
              <div className="ml-5 w-0 flex-1">
                <dl>
                  <dt className="text-sm font-medium text-gray-500 truncate">
                    В использовании
                  </dt>
                  <dd className="text-2xl font-semibold text-green-600">
                    {globalStats?.inUse ?? 0}
                  </dd>
                </dl>
              </div>
            </div>
          </div>
        </div>

        <div className="bg-white overflow-hidden shadow rounded-lg">
          <div className="p-5">
            <div className="flex items-center">
              <div className="flex-shrink-0">
                <span className="text-3xl">🔄</span>
              </div>
              <div className="ml-5 w-0 flex-1">
                <dl>
                  <dt className="text-sm font-medium text-gray-500 truncate">
                    На заправке
                  </dt>
                  <dd className="text-2xl font-semibold text-yellow-600">
                    {globalStats?.refilling ?? 0}
                  </dd>
                </dl>
              </div>
            </div>
          </div>
        </div>

        <div className="bg-white overflow-hidden shadow rounded-lg">
          <div className="p-5">
            <div className="flex items-center">
              <div className="flex-shrink-0">
                <span className="text-3xl">🗑️</span>
              </div>
              <div className="ml-5 w-0 flex-1">
                <dl>
                  <dt className="text-sm font-medium text-gray-500 truncate">
                    Утилизировано
                  </dt>
                  <dd className="text-2xl font-semibold text-red-600">
                    {globalStats?.retired ?? 0}
                  </dd>
                </dl>
              </div>
            </div>
          </div>
        </div>

        <div className="bg-white overflow-hidden shadow rounded-lg">
          <div className="p-5">
            <div className="flex items-center">
              <div className="flex-shrink-0">
                <span className="text-3xl">🔁</span>
              </div>
              <div className="ml-5 w-0 flex-1">
                <dl>
                  <dt className="text-sm font-medium text-gray-500 truncate">
                    Всего заправок
                  </dt>
                  <dd className="text-2xl font-semibold text-blue-600">
                    {globalStats?.totalRefillsAllTime ?? 0}
                  </dd>
                </dl>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div className="mb-8 bg-white shadow rounded-lg p-6">
        <h3 className="text-lg font-medium text-gray-900 mb-6">
          Распределение утилизированных картриджей по типам
        </h3>

        {retiredChartsByModel.length === 0 ? (
          <p className="text-sm text-gray-500">
            Пока нет утилизированных картриджей.
          </p>
        ) : (
          <div className="flex gap-4 overflow-x-auto pb-2">
            {retiredChartsByModel.map((chart) => (
              <div
                key={chart.model}
                className="min-w-[280px] flex-1 max-w-[340px] border rounded-lg p-3 bg-gray-50 shrink-0"
              >
                <h4 className="text-sm font-semibold text-gray-800 mb-3 leading-snug">
                  Количество заправок до утилизации для картриджей типа {chart.model}
                </h4>

                <div className="flex items-center gap-2">
                  <div className="w-5 text-right text-[10px] text-gray-500 origin-left -rotate-90 whitespace-nowrap">
                    Кол-во
                  </div>

                  <div className="flex-1 min-w-0">
                    <div className="h-36 flex items-end gap-2 border-l border-b border-gray-200 px-2 pt-3">
                      {chart.buckets.map((bucket) => {
                        const height = Math.max((bucket.y / maxYAcrossCharts) * 100, 10)

                        return (
                          <div
                            key={`${chart.model}-${bucket.x}`}
                            className="flex-1 flex flex-col items-center justify-end h-full"
                          >
                            <span className="text-[10px] text-gray-500 mb-1">{bucket.y}</span>
                            <div
                              className="w-full max-w-8 bg-red-500 rounded-t-md"
                              style={{ height: `${height}%` }}
                              title={`${bucket.x} заправок: ${bucket.y} картриджа`}
                            />
                            <span className="text-[10px] text-gray-600 mt-1">{bucket.x}</span>
                          </div>
                        )
                      })}
                    </div>
                    <div className="mt-2 text-center text-[10px] text-gray-500">
                      Заправки
                    </div>
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <div className="bg-white shadow rounded-lg p-6">
          <h3 className="text-lg font-medium text-gray-900 mb-4">
            Статистика заправок за период
          </h3>
          <div className="space-y-4">
            <div>
              <label className="block text-sm font-medium text-gray-700 mb-1">
                Начало периода
              </label>
              <input
                type="date"
                value={periodStart}
                onChange={(e) => setPeriodStart(e.target.value)}
                className="w-full px-3 py-2 border border-gray-300 rounded-md focus:outline-none focus:ring-2 focus:ring-blue-500"
              />
            </div>
            <div>
              <label className="block text-sm font-medium text-gray-700 mb-1">
                Конец периода
              </label>
              <input
                type="date"
                value={periodEnd}
                onChange={(e) => setPeriodEnd(e.target.value)}
                className="w-full px-3 py-2 border border-gray-300 rounded-md focus:outline-none focus:ring-2 focus:ring-blue-500"
              />
            </div>
            <button
              onClick={handleLoadStats}
              disabled={loading || !periodStart || !periodEnd}
              className="w-full px-4 py-2 bg-blue-600 text-white rounded-md hover:bg-blue-700 disabled:opacity-50 font-medium"
            >
              {loading ? 'Загрузка...' : 'Показать статистику'}
            </button>

            {refillsStats && (
              <div className="mt-4 p-4 bg-gray-50 rounded-md">
                <div className="grid grid-cols-2 gap-4">
                  <div>
                    <p className="text-sm text-gray-500">Всего заправок</p>
                    <p className="text-2xl font-semibold text-gray-900">
                      {refillsStats.totalRefills}
                    </p>
                  </div>
                  <div>
                    <p className="text-sm text-gray-500">Уникальных картриджей</p>
                    <p className="text-2xl font-semibold text-gray-900">
                      {refillsStats.uniqueCartridges}
                    </p>
                  </div>
                </div>
              </div>
            )}
          </div>
        </div>

        <div className="bg-white shadow rounded-lg p-6">
          <h3 className="text-lg font-medium text-gray-900 mb-4">Экспорт данных</h3>
          <p className="text-gray-600 mb-4">
            Выгрузите статистику заправок за выбранный период
          </p>
          <div className="space-y-3">
            <button
              onClick={() => handleExport('csv')}
              disabled={exporting !== null || !periodStart || !periodEnd}
              className="w-full px-4 py-2 bg-green-600 text-white rounded-md hover:bg-green-700 font-medium disabled:opacity-50 flex items-center justify-center"
            >
              {exporting === 'csv' ? (
                <span className="flex items-center">
                  <svg className="animate-spin -ml-1 mr-3 h-5 w-5 text-white" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24">
                    <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4"></circle>
                    <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
                  </svg>
                  Экспорт...
                </span>
              ) : (
                '📥 Экспорт в CSV'
              )}
            </button>
            <button
              onClick={() => handleExport('txt')}
              disabled={exporting !== null || !periodStart || !periodEnd}
              className="w-full px-4 py-2 bg-gray-600 text-white rounded-md hover:bg-gray-700 font-medium disabled:opacity-50 flex items-center justify-center"
            >
              {exporting === 'txt' ? (
                <span className="flex items-center">
                  <svg className="animate-spin -ml-1 mr-3 h-5 w-5 text-white" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24">
                    <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4"></circle>
                    <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
                  </svg>
                  Экспорт...
                </span>
              ) : (
                '📄 Экспорт в TXT'
              )}
            </button>
          </div>
          {!periodStart || !periodEnd ? (
            <p className="mt-3 text-sm text-gray-500">
              Выберите период для экспорта данных
            </p>
          ) : (
            <p className="mt-3 text-sm text-gray-500">
              Период: {periodStart} — {periodEnd}
            </p>
          )}

          <div className="mt-6 pt-6 border-t">
            <h4 className="text-sm font-medium text-gray-700 mb-2">О системе</h4>
            <dl className="space-y-2 text-sm">
              <div className="flex justify-between">
                <dt className="text-gray-500">Версия:</dt>
                <dd className="text-gray-900">0.2.0</dd>
              </div>
              <div className="flex justify-between">
                <dt className="text-gray-500">База данных:</dt>
                <dd className="text-gray-900">SQLite (WAL)</dd>
              </div>
              <div className="flex justify-between">
                <dt className="text-gray-500">API:</dt>
                <dd className="text-gray-900">gRPC + REST</dd>
              </div>
            </dl>
          </div>
        </div>
      </div>
    </div>
  )
}
