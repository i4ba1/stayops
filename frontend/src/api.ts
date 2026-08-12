export type AvailabilityItem = {
  roomTypeId: string
  roomTypeName: string
  capacity: number
  ratePlanId: string
  nightlyRate: string
  availableUnits: number
}

export type Reservation = {
  id: string
  confirmationCode: string
  status: string
  checkInDate: string
  checkOutDate: string
  currency: string
  totalAmount: string
  ownershipToken?: string
}

const baseURL = import.meta.env.VITE_API_URL ?? 'http://localhost:8080'

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${baseURL}${path}`, init)
  const body = await response.json()
  if (!response.ok) throw new Error(body.error?.message ?? 'Request failed')
  return body.data as T
}

export function availability(propertyId: string, checkIn: string, checkOut: string, adults: number) {
  const query = new URLSearchParams({ checkIn, checkOut, adults: String(adults) })
  return request<{ items: AvailabilityItem[] }>(`/api/v1/properties/${propertyId}/availability?${query}`)
}

export function createReservation(payload: object, idempotencyKey: string) {
  return request<Reservation>('/api/v1/reservations', { method: 'POST', headers: { 'Content-Type': 'application/json', 'Idempotency-Key': idempotencyKey }, body: JSON.stringify(payload) })
}

export function cancelReservation(id: string, token: string) {
  return request<{ status: string }>(`/api/v1/reservations/${id}/cancel`, { method: 'POST', headers: { 'X-Guest-Token': token } })
}
