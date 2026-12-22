import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { AnalyticsPage } from './AnalyticsPage'

vi.mock('../store/cartridgeStore', () => ({
  useCartridgeStore: () => ({
    cartridges: [],
    globalStats: null,
    fetchGlobalStats: vi.fn(),
    fetchCartridges: vi.fn(),
  }),
}))

afterEach(cleanup)

it('shows the version supplied by the build', () => {
  render(<AnalyticsPage />)
  expect(screen.getByText(import.meta.env.VITE_APP_VERSION)).toBeTruthy()
})
