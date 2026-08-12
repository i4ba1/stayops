import { afterEach, describe, expect, it, vi } from 'vitest'
import { availability, createReservation } from './api'

describe('booking API client', () => {
  afterEach(() => vi.restoreAllMocks())

  it('requests availability with date and occupancy filters', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: { items: [] } }), { status: 200 }))
    await availability('property-id', '2026-09-01', '2026-09-03', 2)
    expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining('checkIn=2026-09-01'), undefined)
    expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining('adults=2'), undefined)
  })

  it('sends the idempotency key for a reservation request', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: { id: 'id' } }), { status: 201 }))
    await createReservation({ propertyId: 'property-id' }, 'retry-key')
    expect(fetchMock).toHaveBeenCalledWith(expect.any(String), expect.objectContaining({ headers: expect.objectContaining({ 'Idempotency-Key': 'retry-key' }) }))
  })
})
