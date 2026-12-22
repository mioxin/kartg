import { expect, it } from 'vitest'
import { api } from './api'
import { API_VERSION } from './version'

it('uses the generated API version for requests', () => {
  expect(api.getUri({ url: '/cartridges' })).toBe(`/api/${API_VERSION}/cartridges`)
})
