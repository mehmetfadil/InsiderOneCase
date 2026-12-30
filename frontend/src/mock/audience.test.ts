import { expect, it } from 'vitest'

import type { ProblemKind } from '../api/types'
import { readAudience } from './audience'
import { CART_BRIEF, DEMO_BRIEFS } from './seed'

it.each<[string, ProblemKind, string[]]>([
  ['10% off for people with something in their cart.', 'missing_period', ['something in their cart']],
  ['Sepetinde ürün olan Ankara müşterilerine %10 indirim', 'missing_period', ['Sepetinde']],
  ['10% off for people who bought something', 'missing_period', ['bought something']],
  ['10% off for customers with 3 purchases', 'missing_comparison', ['3 purchases']],
  ['10% off for customers who spent 500 TL', 'missing_comparison', ['spent 500 TL']],
  ['10% off for customers who spent over 500', 'missing_currency', ['spent over 500']],
  ['10% off for customers who spent over $500', 'unsupported_currency', ['$500']],
  ['10% off for customers who spent over 1234 500 TL', 'unclear_amount', ['1234 500 TL']],
  ['iki bin 500 TL üzeri harcayanlara %10 indirim', 'unclear_amount', ['bin 500 TL']],
  ['10% off for our loyal customers', 'not_understood', ['loyal']],
  ['Sepete ürün ekleyip almayanlara %10 indirim, 3 gün geçerli', 'missing_period', ['Sepete', 'almayan']],
  ['10% off for our customers', 'missing_audience', []],
])('assumes nothing in "%s"', (brief, kind, conditions) => {
  expect(readAudience(brief).problem).toMatchObject({ kind, conditions, can_retry: false })
})

it.each([
  ['more than 3 purchases', 'more_than'],
  ['at least 3 purchases', 'at_least'],
  ['fewer than 3 purchases', 'less_than'],
  ['at most 3 purchases', 'at_most'],
  ['exactly 3 purchases', 'exactly'],
  ["3'ten fazla alışveriş", 'more_than'],
])('tells the comparison in "%s"', (text, comparison) => {
  expect(readAudience(`10% off for ${text}`).conditions).toEqual([
    { type: 'purchase_count', comparison, count: 3 },
  ])
})

it.each([
  ['who spent over 500 TL', 'more_than'],
  ['who spent under 500 TL', 'less_than'],
  ["500 TL'den fazla harcayanlar", 'more_than'],
])('tells the comparison of the amount in "%s"', (text, comparison) => {
  expect(readAudience(`10% off for people ${text}`).conditions).toEqual([
    { type: 'total_spend', comparison, amount_minor: 50_000 },
  ])
})

it.each([
  ['who never bought anything', 'exactly', 0],
  ['who bought before', 'at_least', 1],
])('needs no period for people "%s"', (text, comparison, count) => {
  expect(readAudience(`10% off for people ${text}`).conditions).toEqual([
    { type: 'purchase_count', comparison, count },
  ])
})

it('reads the period of the sample brief for both conditions', () => {
  expect(readAudience(CART_BRIEF).conditions).toEqual([
    { type: 'city', cities: ['İstanbul'] },
    { type: 'added_to_cart', days: 30 },
    { type: 'not_purchased', days: 30 },
  ])
})

it.each(['son 30 gün için', '30 gün için'])('reads a period at the end: "%s"', (period) => {
  const brief = `%30 indirim yapmak istiyorum istanbulda yaşayan ve sepete ürün ekleyip almayanlara ${period}`
  expect(readAudience(brief).conditions).toEqual([
    { type: 'city', cities: ['İstanbul'] },
    { type: 'added_to_cart', days: 30 },
    { type: 'not_purchased', days: 30 },
  ])
})

it('has a demo brief for a missing period', () => {
  const { brief } = DEMO_BRIEFS.find(({ label }) => label === 'Missing period')!
  expect(readAudience(brief).problem?.kind).toBe('missing_period')
})
