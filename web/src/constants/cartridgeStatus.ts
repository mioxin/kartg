import type { TFunction } from 'i18next'

export const CARTRIDGE_STATUS = {
  IN_USE: 'CARTRIDGE_STATUS_IN_USE',
  REFILLING: 'CARTRIDGE_STATUS_REFILLING',
  RETIRED: 'CARTRIDGE_STATUS_RETIRED',
} as const

export interface CartridgeStatusMeta {
  labelKey: 'status.inUse' | 'status.refilling' | 'status.retired' | 'status.unspecified'
  badgeClass: string
}

export const CARTRIDGE_STATUS_META: Record<string, CartridgeStatusMeta> = {
  [CARTRIDGE_STATUS.IN_USE]: {
    labelKey: 'status.inUse',
    badgeClass: 'bg-green-100 text-green-800',
  },
  [CARTRIDGE_STATUS.REFILLING]: {
    labelKey: 'status.refilling',
    badgeClass: 'bg-yellow-100 text-yellow-800',
  },
  [CARTRIDGE_STATUS.RETIRED]: {
    labelKey: 'status.retired',
    badgeClass: 'bg-red-100 text-red-800',
  },
}

export function getCartridgeStatusDisplay(
  status: string | undefined,
  t: TFunction
): { label: string; badgeClass: string } {
  if (!status) {
    return { label: '', badgeClass: 'bg-gray-100 text-gray-800' }
  }
  const meta = CARTRIDGE_STATUS_META[status]
  if (!meta) {
    return { label: status, badgeClass: 'bg-gray-100 text-gray-800' }
  }
  return { label: t(meta.labelKey), badgeClass: meta.badgeClass }
}
