export const SUPPORTED_LOCALES = ['ru', 'en'] as const
export type AppLocale = (typeof SUPPORTED_LOCALES)[number]

export const DEFAULT_LOCALE: AppLocale = 'ru'
export const LOCALE_STORAGE_KEY = 'kartg_locale'

const INTL_LOCALE_MAP: Record<AppLocale, string> = {
  ru: 'ru-RU',
  en: 'en-US',
}

/**
 * Normalizes a locale tag (e.g. "en-US", "ru_RU") to a supported AppLocale, or null if unsupported.
 */
export function normalizeLocale(raw: string | null | undefined): AppLocale | null {
  if (!raw) return null
  const base = raw.trim().toLowerCase().split(/[-_]/)[0]
  return base === 'ru' || base === 'en' ? base : null
}

/**
 * Resolves initial locale in strict order:
 * 1. localStorage value
 * 2. browser locale (navigator.languages / navigator.language)
 * 3. Russian fallback
 */
export function resolveInitialLocale(): AppLocale {
  if (typeof window !== 'undefined') {
    const saved = normalizeLocale(window.localStorage.getItem(LOCALE_STORAGE_KEY))
    if (saved) return saved

    const browserLocales =
      typeof navigator !== 'undefined'
        ? navigator.languages?.length
          ? navigator.languages
          : navigator.language
            ? [navigator.language]
            : []
        : []

    for (const candidate of browserLocales) {
      const normalized = normalizeLocale(candidate)
      if (normalized) return normalized
    }
  }
  return DEFAULT_LOCALE
}

export function getIntlLocale(locale: AppLocale): string {
  return INTL_LOCALE_MAP[locale] ?? INTL_LOCALE_MAP[DEFAULT_LOCALE]
}
