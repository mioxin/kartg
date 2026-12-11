import type { TFunction } from 'i18next'

export type RoleTranslationKey = 'roles.admin' | 'roles.analyst' | 'roles.user'

export function getRoleLabelKey(role: string | undefined): RoleTranslationKey {
  switch (role) {
    case 'admin':
      return 'roles.admin'
    case 'analyst':
      return 'roles.analyst'
    default:
      return 'roles.user'
  }
}

export function getRoleLabel(role: string | undefined, t: TFunction): string {
  return t(getRoleLabelKey(role))
}
