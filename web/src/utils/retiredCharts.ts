import type { Cartridge } from '../api/api'

export type RetiredChartBucket = {
  x: number
  y: number
}

export type RetiredChartByModel = {
  model: string
  buckets: RetiredChartBucket[]
}

export const buildRetiredChartsByModel = (
  cartridges: Pick<Cartridge, 'model' | 'status' | 'totalRefills'>[],
  unknownModelLabel = ''
): RetiredChartByModel[] => {
  const grouped = new Map<string, Map<number, number>>()

  for (const cartridge of cartridges) {
    if (cartridge.status !== 'CARTRIDGE_STATUS_RETIRED') continue

    const model = cartridge.model?.trim() || unknownModelLabel
    const refillCount = Number(cartridge.totalRefills ?? 0)

    if (!Number.isFinite(refillCount)) continue

    if (!grouped.has(model)) {
      grouped.set(model, new Map<number, number>())
    }

    const buckets = grouped.get(model)!
    buckets.set(refillCount, (buckets.get(refillCount) ?? 0) + 1)
  }

  return Array.from(grouped.entries())
    .map(([model, bucketMap]) => ({
      model,
      buckets: Array.from(bucketMap.entries())
        .map(([x, y]) => ({ x, y }))
        .sort((a, b) => a.x - b.x),
    }))
    .sort((a, b) => a.model.localeCompare(b.model))
}
