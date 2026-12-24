import { afterEach, describe, expect, it, vi } from 'vitest'
import { Cartridge, cartridgeApi, ListCartridgesResponse } from '../api/api'
import { useCartridgeStore } from './cartridgeStore'

const makeCartridge = (id: string): Cartridge => ({
  id,
  model: 'Model',
  status: 'CARTRIDGE_STATUS_IN_USE',
  totalRefills: 0,
  createdAt: '2025-01-01T00:00:00Z',
})

describe('cartridge store list requests', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    useCartridgeStore.setState({
      cartridges: [],
      totalCount: 0,
      loading: false,
      error: null,
      listQuery: {
        page: 1,
        pageSize: 50,
        search: '',
        status: '',
        sortField: 'createdAt',
        sortDesc: true,
      },
    })
  })

  it('does not replace newer sorted rows with a stale response', async () => {
    let resolveOlder!: (response: ListCartridgesResponse) => void
    const olderResponse = new Promise<ListCartridgesResponse>(resolve => {
      resolveOlder = resolve
    })
    const listSpy = vi.spyOn(cartridgeApi, 'list')
      .mockReturnValueOnce(olderResponse)
      .mockResolvedValueOnce({ cartridges: [makeCartridge('newer')], totalCount: 1 })

    const fetchOlder = useCartridgeStore.getState().fetchCartridges(1, 20, '', '', 'model', false)
    const fetchNewer = useCartridgeStore.getState().fetchCartridges(1, 20, '', '', 'status', true)

    await fetchNewer
    resolveOlder({ cartridges: [makeCartridge('older')], totalCount: 1 })
    await fetchOlder

    expect(listSpy.mock.calls[0][6]?.aborted).toBe(true)
    expect(useCartridgeStore.getState().cartridges.map(cartridge => cartridge.id)).toEqual(['newer'])
    expect(useCartridgeStore.getState().listQuery.sortField).toBe('status')
  })
})
