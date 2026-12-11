import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import ru from './locales/ru.json'
import en from './locales/en.json'
import {
  AppLocale,
  DEFAULT_LOCALE,
  LOCALE_STORAGE_KEY,
  SUPPORTED_LOCALES,
  normalizeLocale,
  resolveInitialLocale,
} from './config'

const resources = {
  ru: { translation: ru },
  en: { translation: en },
} as const

function syncDocumentMetadata(locale: AppLocale): void {
  if (typeof document === 'undefined') return
  document.documentElement.lang = locale
  document.title = i18n.t('app.documentTitle')
}

const initialLocale = resolveInitialLocale()

void i18n.use(initReactI18next).init({
  resources,
  lng: initialLocale,
  fallbackLng: DEFAULT_LOCALE,
  supportedLngs: [...SUPPORTED_LOCALES],
  interpolation: {
    escapeValue: false,
  },
  returnNull: false,
})

syncDocumentMetadata(initialLocale)

export function getCurrentLocale(): AppLocale {
  return normalizeLocale(i18n.resolvedLanguage ?? i18n.language) ?? DEFAULT_LOCALE
}

export function setAppLocale(locale: string): AppLocale {
  const nextLocale = normalizeLocale(locale) ?? DEFAULT_LOCALE
  if (typeof window !== 'undefined') {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, nextLocale)
  }
  if (getCurrentLocale() !== nextLocale || i18n.language !== nextLocale) {
    void i18n.changeLanguage(nextLocale)
  }
  syncDocumentMetadata(nextLocale)
  return nextLocale
}

export default i18n
