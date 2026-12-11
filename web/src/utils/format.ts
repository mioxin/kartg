import { AppLocale, getIntlLocale } from '../i18n/config'

const parseValidDate = (value: string | Date): Date | null => {
  const date = value instanceof Date ? value : new Date(value)
  return Number.isNaN(date.getTime()) ? null : date
}

/**
 * Formats a date string or Date object using the active application locale.
 * Supports ISO date-only strings (YYYY-MM-DD) without timezone drift.
 */
export const formatDate = (value: string | Date, locale: AppLocale): string => {
  if (typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value)) {
    const [year, month, day] = value.split('-').map(Number)
    const localDate = new Date(Date.UTC(year, month - 1, day))
    return new Intl.DateTimeFormat(getIntlLocale(locale)).format(localDate)
  }
  const date = parseValidDate(value)
  if (!date) return '—'
  return new Intl.DateTimeFormat(getIntlLocale(locale)).format(date)
}

export const formatDateTime = (value: string | Date, locale: AppLocale): string => {
  const date = parseValidDate(value)
  if (!date) return '—'
  return new Intl.DateTimeFormat(getIntlLocale(locale), {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(date)
}

export const formatNumber = (value: number, locale: AppLocale): string => {
  return new Intl.NumberFormat(getIntlLocale(locale)).format(value)
}
