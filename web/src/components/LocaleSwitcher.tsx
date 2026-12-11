import React from 'react'
import { useTranslation } from 'react-i18next'
import { AppLocale, SUPPORTED_LOCALES } from '../i18n/config'
import { getCurrentLocale, setAppLocale } from '../i18n'

const NATIVE_LOCALE_NAMES: Record<AppLocale, string> = {
  ru: 'Русский',
  en: 'English',
}

export const LocaleSwitcher: React.FC = () => {
  const { t } = useTranslation()
  const currentLocale = getCurrentLocale()

  return (
    <select
      value=""
      onChange={(e) => setAppLocale(e.target.value)}
      aria-label={t('nav.languageLabel')}
      className="w-[3ch] min-w-[3ch] max-w-[3ch] border border-gray-300 rounded-md bg-white px-2 py-1 text-xs font-medium text-gray-700 focus:outline-none focus:ring-2 focus:ring-blue-500 focus:border-transparent"
    >
      <option value="" disabled hidden>{currentLocale.toUpperCase()}</option>
      {SUPPORTED_LOCALES.map((locale) => (
        <option key={locale} value={locale}>{NATIVE_LOCALE_NAMES[locale]}</option>
      ))}
    </select>
  )
}
