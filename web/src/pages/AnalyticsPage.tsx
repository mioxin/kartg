import React, { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useCartridgeStore } from '../store/cartridgeStore'
import { analyticsApi, downloadFile } from '../api/api'
import { buildRetiredChartsByModel } from '../utils/retiredCharts'
import { getCurrentLocale } from '../i18n'
import { formatDate, formatNumber } from '../utils/format'

const getEndOfDayISOString = (dateString: string): string => {
  const [year, month, day] = dateString.split('-').map(Number)
  const date = new Date(Date.UTC(year, month - 1, day, 23, 59, 59, 999))
  return date.toISOString()
}

export const AnalyticsPage: React.FC = () => {
  const { t } = useTranslation()
  const locale = getCurrentLocale()
  const { cartridges, globalStats, fetchGlobalStats, fetchCartridges } = useCartridgeStore()
  const [refillsStats, setRefillsStats] = useState<{ totalRefills: number; uniqueCartridges: number } | null>(null)
  const [periodStart, setPeriodStart] = useState('')
  const [periodEnd, setPeriodEnd] = useState('')
  const [loading, setLoading] = useState(false)
  const [exporting, setExporting] = useState<'csv' | 'txt' | null>(null)

  const unknownModelLabel = t('common.unknown')
  const retiredChartsByModel = useMemo(
    () => buildRetiredChartsByModel(cartridges, unknownModelLabel),
    [cartridges, unknownModelLabel]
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
      const earliest = new Date(Math.min(...dates.map((date) => date.getTime())))
      const latest = new Date(Math.max(...dates.map((date) => date.getTime())))
      setPeriodStart((current) => current || formatDate(earliest, locale))
      setPeriodEnd((current) => current || formatDate(latest, locale))
    }
  }, [cartridges, locale])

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
      <h2 className="text-2xl font-bold text-gray-900 mb-6">{t('analytics.title')}</h2>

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
                    {t('analytics.totalCartridges')}
                  </dt>
                  <dd className="text-2xl font-semibold text-gray-900">
                    {formatNumber(globalStats?.totalCartridges ?? 0, locale)}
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
                    {t('analytics.inUse')}
                  </dt>
                  <dd className="text-2xl font-semibold text-green-600">
                    {formatNumber(globalStats?.inUse ?? 0, locale)}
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
                    {t('analytics.refilling')}
                  </dt>
                  <dd className="text-2xl font-semibold text-yellow-600">
                    {formatNumber(globalStats?.refilling ?? 0, locale)}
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
                    {t('analytics.retired')}
                  </dt>
                  <dd className="text-2xl font-semibold text-red-600">
                    {formatNumber(globalStats?.retired ?? 0, locale)}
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
                    {t('analytics.totalRefills')}
                  </dt>
                  <dd className="text-2xl font-semibold text-blue-600">
                    {formatNumber(globalStats?.totalRefillsAllTime ?? 0, locale)}
                  </dd>
                </dl>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div className="mb-8 bg-white shadow rounded-lg p-6">
        <h3 className="text-lg font-medium text-gray-900 mb-6">
          {t('analytics.retiredChartsTitle')}
        </h3>

        {retiredChartsByModel.length === 0 ? (
          <p className="text-sm text-gray-500">
            {t('analytics.retiredChartsEmpty')}
          </p>
        ) : (
          <div className="flex gap-4 overflow-x-auto pb-2">
            {retiredChartsByModel.map((chart) => (
              <div
                key={chart.model}
                className="min-w-[280px] flex-1 max-w-[340px] border rounded-lg p-3 bg-gray-50 shrink-0"
              >
                <h4 className="text-sm font-semibold text-gray-800 mb-3 leading-snug">
                  {t('analytics.chartTitle', { model: chart.model })}
                </h4>

                <div className="flex items-center gap-2">
                  <div className="w-5 text-right text-[10px] text-gray-500 origin-left -rotate-90 whitespace-nowrap">
                    {t('analytics.axisCount')}
                  </div>

                  <div className="flex-1 min-w-0">
                    <div className="h-36 flex items-end gap-2 border-l border-b border-gray-200 px-2 pt-3">
                      {chart.buckets.map((bucket) => {
                        const height = Math.max((bucket.y / maxYAcrossCharts) * 100, 10)
                        const tooltipText = t('analytics.chartTooltip', {
                          refills: t('analytics.refillsCount', { count: bucket.x }),
                          cartridges: t('analytics.cartridgesCount', { count: bucket.y }),
                        })

                        return (
                          <div
                            key={`${chart.model}-${bucket.x}`}
                            className="flex-1 flex flex-col items-center justify-end h-full"
                          >
                            <span className="text-[10px] text-gray-500 mb-1">{formatNumber(bucket.y, locale)}</span>
                            <div
                              className="w-full max-w-8 bg-red-500 rounded-t-md"
                              style={{ height: `${height}%` }}
                              title={tooltipText}
                            />
                            <span className="text-[10px] text-gray-600 mt-1">{formatNumber(bucket.x, locale)}</span>
                          </div>
                        )
                      })}
                    </div>
                    <div className="mt-2 text-center text-[10px] text-gray-500">
                      {t('analytics.axisRefills')}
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
            {t('analytics.periodStatsTitle')}
          </h3>
          <div className="space-y-4">
            <div>
              <label className="block text-sm font-medium text-gray-700 mb-1">
                {t('analytics.periodStart')}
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
                {t('analytics.periodEnd')}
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
              {loading ? t('analytics.loading') : t('analytics.showStats')}
            </button>

            {refillsStats && (
              <div className="mt-4 p-4 bg-gray-50 rounded-md">
                <div className="grid grid-cols-2 gap-4">
                  <div>
                    <p className="text-sm text-gray-500">{t('analytics.totalRefills')}</p>
                    <p className="text-2xl font-semibold text-gray-900">
                      {formatNumber(refillsStats.totalRefills, locale)}
                    </p>
                  </div>
                  <div>
                    <p className="text-sm text-gray-500">{t('analytics.uniqueCartridges')}</p>
                    <p className="text-2xl font-semibold text-gray-900">
                      {formatNumber(refillsStats.uniqueCartridges, locale)}
                    </p>
                  </div>
                </div>
              </div>
            )}
          </div>
        </div>

        <div className="bg-white shadow rounded-lg p-6">
          <h3 className="text-lg font-medium text-gray-900 mb-4">{t('analytics.exportTitle')}</h3>
          <p className="text-gray-600 mb-4">
            {t('analytics.exportDescription')}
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
                  {t('analytics.exporting')}
                </span>
              ) : (
                t('analytics.exportCsv')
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
                  {t('analytics.exporting')}
                </span>
              ) : (
                t('analytics.exportTxt')
              )}
            </button>
          </div>
          {!periodStart || !periodEnd ? (
            <p className="mt-3 text-sm text-gray-500">
              {t('analytics.selectPeriodPrompt')}
            </p>
          ) : (
            <p className="mt-3 text-sm text-gray-500">
              {t('analytics.selectedPeriod', {
                start: formatDate(periodStart, locale),
                end: formatDate(periodEnd, locale),
              })}
            </p>
          )}

          <div className="mt-6 pt-6 border-t">
            <h4 className="text-sm font-medium text-gray-700 mb-2">{t('analytics.aboutTitle')}</h4>
            <dl className="space-y-2 text-sm">
              <div className="flex justify-between">
                <dt className="text-gray-500">{t('analytics.versionLabel')}</dt>
                <dd className="text-gray-900">{import.meta.env.VITE_APP_VERSION}</dd>
              </div>
              <div className="flex justify-between">
                <dt className="text-gray-500">{t('analytics.databaseLabel')}</dt>
                <dd className="text-gray-900">{t('analytics.databaseValue')}</dd>
              </div>
              <div className="flex justify-between">
                <dt className="text-gray-500">{t('analytics.apiLabel')}</dt>
                <dd className="text-gray-900">{t('analytics.apiValue')}</dd>
              </div>
            </dl>
          </div>
        </div>
      </div>
    </div>
  )
}
