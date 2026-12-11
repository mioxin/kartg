import 'i18next'
import type ru from './locales/ru.json'
import type en from './locales/en.json'

declare module 'i18next' {
  interface CustomTypeOptions {
    defaultNS: 'translation'
    returnNull: false
    resources: {
      translation: typeof ru
    }
  }
}

type StripPluralSuffix<K extends string> = K extends `${infer Base}_${'zero' | 'one' | 'two' | 'few' | 'many' | 'other'}`
  ? Base
  : K

type NormalizedKeys<T> = {
  [NS in keyof T]: T[NS] extends Record<string, string>
    ? { [K in keyof T[NS] & string as StripPluralSuffix<K>]: true }
    : never
}

type AssertExact<A, B> = [A] extends [B] ? ([B] extends [A] ? true : never) : never

// Compile-time assertion ensuring ru.json and en.json expose identical sections and base keys.
export type LocaleParityCheck = AssertExact<NormalizedKeys<typeof ru>, NormalizedKeys<typeof en>>
declare const localeParityVerified: LocaleParityCheck
void localeParityVerified
