<script setup lang="ts">
import { computed, ref } from 'vue'
import { availability, cancelReservation, createReservation, type AvailabilityItem, type Reservation } from './api'

const propertyId = '00000000-0000-0000-0000-000000000001'
const today = new Date().toISOString().slice(0, 10)
const tomorrow = new Date(Date.now() + 86400000).toISOString().slice(0, 10)
const checkIn = ref(today)
const checkOut = ref(tomorrow)
const adults = ref(1)
const offers = ref<AvailabilityItem[]>([])
const selected = ref<AvailabilityItem | null>(null)
const guest = ref({ name: '', email: '', phone: '' })
const reservation = ref<Reservation | null>(null)
const loading = ref(false)
const error = ref('')
const submittedKey = ref('')

const nights = computed(() => Math.max(1, Math.round((Date.parse(checkOut.value) - Date.parse(checkIn.value)) / 86400000)))
const displayPrice = computed(() => selected.value ? Number(selected.value.nightlyRate).toLocaleString('id-ID', { style: 'currency', currency: 'IDR' }) : '')

async function search() {
  loading.value = true; error.value = ''; selected.value = null
  try { offers.value = (await availability(propertyId, checkIn.value, checkOut.value, adults.value)).items }
  catch (cause) { error.value = message(cause) }
  finally { loading.value = false }
}

async function book() {
  if (!selected.value) return
  loading.value = true; error.value = ''
  if (!submittedKey.value) submittedKey.value = crypto.randomUUID()
  try {
    reservation.value = await createReservation({ propertyId, guest: guest.value, checkInDate: checkIn.value, checkOutDate: checkOut.value, rooms: [{ roomTypeId: selected.value.roomTypeId, ratePlanId: selected.value.ratePlanId, quantity: 1 }] }, submittedKey.value)
    localStorage.setItem(`stayops:reservation:${reservation.value.id}`, reservation.value.ownershipToken ?? '')
  } catch (cause) { error.value = message(cause) }
  finally { loading.value = false }
}

async function cancel() {
  if (!reservation.value) return
  loading.value = true; error.value = ''
  try { await cancelReservation(reservation.value.id, reservation.value.ownershipToken ?? ''); reservation.value.status = 'CANCELLED' }
  catch (cause) { error.value = message(cause) }
  finally { loading.value = false }
}
function message(cause: unknown) { return cause instanceof Error ? cause.message : 'Something went wrong.' }
</script>

<template>
  <main>
    <header><p class="eyebrow">StayOps Demo Hotel</p><h1>Reserve with confidence.</h1><p>Real-time availability backed by transactional inventory.</p></header>
    <p v-if="error" class="error" role="alert">{{ error }}</p>

    <section v-if="!reservation" class="card">
      <h2>Find a room</h2>
      <form class="search" @submit.prevent="search">
        <label>Check-in<input v-model="checkIn" required :min="today" type="date" /></label>
        <label>Check-out<input v-model="checkOut" required :min="checkIn" type="date" /></label>
        <label>Guests<input v-model.number="adults" required min="1" max="8" type="number" /></label>
        <button :disabled="loading">{{ loading ? 'Searching…' : 'Search availability' }}</button>
      </form>
      <div v-if="offers.length" class="offers">
        <button v-for="offer in offers" :key="offer.roomTypeId" class="offer" :class="{ selected: selected?.roomTypeId === offer.roomTypeId }" @click="selected = offer">
          <strong>{{ offer.roomTypeName }}</strong><span>Sleeps {{ offer.capacity }} · {{ offer.availableUnits }} left</span><b>{{ Number(offer.nightlyRate).toLocaleString('id-ID', { style: 'currency', currency: 'IDR' }) }} / night</b>
        </button>
      </div>
    </section>

    <section v-if="selected && !reservation" class="card checkout">
      <div><h2>Guest details</h2><p>{{ selected.roomTypeName }} for {{ nights }} night<span v-if="nights !== 1">s</span> · {{ displayPrice }} per night</p></div>
      <form @submit.prevent="book">
        <label>Name<input v-model.trim="guest.name" required autocomplete="name" /></label>
        <label>Email<input v-model.trim="guest.email" required type="email" autocomplete="email" /></label>
        <label>Phone<input v-model.trim="guest.phone" autocomplete="tel" /></label>
        <button :disabled="loading">{{ loading ? 'Confirming…' : 'Confirm reservation' }}</button>
      </form>
    </section>

    <section v-if="reservation" class="card confirmation">
      <p class="eyebrow">Reservation {{ reservation.status.toLowerCase() }}</p><h2>{{ reservation.confirmationCode }}</h2>
      <p>{{ reservation.checkInDate }} to {{ reservation.checkOutDate }} · {{ Number(reservation.totalAmount).toLocaleString('id-ID', { style: 'currency', currency: reservation.currency }) }}</p>
      <button v-if="reservation.status === 'CONFIRMED'" class="secondary" :disabled="loading" @click="cancel">Cancel reservation</button>
    </section>
  </main>
</template>
