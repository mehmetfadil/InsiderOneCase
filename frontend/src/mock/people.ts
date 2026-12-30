import type { Recipient } from '../api/types'

export interface Person extends Recipient {
  sms: boolean
  email: boolean
  /** 0 to 99, to pick a share of the people for conditions that are not simulated. */
  bucket: number
}

const FIRST_NAMES = ['Ali', 'Ece', 'Su', 'Zeynep', 'Mehmet', 'Elif', 'Oğuzhan', 'Büşra', 'Emre']
const LONG_FIRST_NAMES = ['Abdurrahman Gazi', 'Muhammed Mustafa', 'Mehmet Abdülkadir']
const LAST_NAMES = ['Ak', 'Kaya', 'Yıldırım', 'Demir', 'Öztürk', 'Büyükşahin', 'Hacıibrahimoğlu']
export const CITIES = ['İstanbul', 'Ankara', 'İzmir', 'Bursa', 'Antalya']

function pick<T>(items: T[], index: number): T {
  return items[index % items.length] as T
}

/** Invented people. The same ones on every start. */
export const PEOPLE: Person[] = Array.from({ length: 3000 }, (_, i) => ({
  user_id: i + 1,
  first_name: i % 90 === 0 ? pick(LONG_FIRST_NAMES, i / 90) : pick(FIRST_NAMES, i * 7 + (i >> 4)),
  last_name: pick(LAST_NAMES, i * 5 + (i >> 3)),
  city: pick(CITIES, (i * 7919 + (i >> 5)) % 8),
  sms: (i * 5 + (i >> 2)) % 9 > 2,
  email: i % 11 > 2,
  bucket: (i * 37) % 100,
}))
