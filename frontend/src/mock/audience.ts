import type { Comparison, Condition, Problem } from '../api/types'
import { CITIES } from './people'

/** Reads the audience by simple text matching. Demo data only. */

export type Audience =
  | { conditions: Condition[]; problem: null }
  | { conditions: null; problem: Problem }

const FOREIGN_AMOUNT = /[$€£]\s?\d+|\d+\s?(?:[$€£]|usd|eur|dollars?|euros?|dolar)/gi
/** "1234 500 TL" or "iki bin 500 TL", but not "2 500 TL" or "2 bin 500 TL". */
const UNCLEAR_AMOUNT = /(?:\d{4,}|(?<!\d\s?)\bbin)\s\d+\s?(?:tl|lira)/gi
/** Also without "last" or "son", but not a period of the offer. */
const PERIOD = /(?<!valid (?:for )?)\b(\d+)\s*(?:gün|days?)(?!\S*\s+(?:geçerli|iade|önce|ago))/i
/** One example of words that the demo does not understand. */
const NOT_UNDERSTOOD = /\bloyal\b|\bsadık\b/gi
const CART = /(?:something|items) in (?:the|their) cart|full cart|\bcart\b|sepet\p{L}*/iu
const NEVER_PURCHASED = /never bought(?: anything)?|hiç alışveriş yapmayan/i
const PURCHASED_BEFORE = /\bbought before\b|daha önce alışveriş yapan/i
const NOT_PURCHASED =
  /alışveriş yapmayan|(?:satın )?alma(?:yan|mış|dı)|(?:not|never|didn'?t) (?:bought|buy)(?: anything)?|no purchase|without buying/i
const PURCHASED = /\bbought(?: something)?\b|satın alan/i
const PURCHASE_COUNT =
  /(\d+)(?:'\S+ (?:fazla|az))?(?: or (?:more|fewer))? (?:purchases?|orders?|alışveriş|sipariş)/i
const SPEND = /spen[dt]\s+(?:[a-z]+\s+){0,2}(\d+)(?:\s*(tl|lira))?/i
const SPEND_TR = /(\d+)(?:\s*(tl|lira))?(?:'\S+)?(?:\s+\S+)?\s+harca/i

/** For a brief and for a follow-up. */
export function amountProblem(text: string): Problem | null {
  const foreign = text.match(FOREIGN_AMOUNT)
  if (foreign) {
    return problem(
      'unsupported_currency',
      'Only Turkish lira is supported. Give every amount in lira.',
      foreign,
    )
  }
  const unclear = text.match(UNCLEAR_AMOUNT)
  if (unclear) {
    return problem(
      'unclear_amount',
      'It is not clear how much an amount is, for example because another number is next to it. Write the amount in digits, for example "2.500 TL", and put a word between it and any other number.',
      unclear,
    )
  }
  return null
}

export function readAudience(brief: string): Audience {
  const amounts = amountProblem(brief)
  if (amounts) return { conditions: null, problem: amounts }
  if (/shoes|ayakkab/i.test(brief)) {
    return stop(
      'unsupported_condition',
      'The audience was not selected, because it needs something the system cannot check.',
      ['people who like red shoes'],
    )
  }

  const notUnderstood = brief.match(NOT_UNDERSTOOD)
  if (notUnderstood) {
    return stop(
      'not_understood',
      'No audience was selected, because a part of the brief was not understood. Write that part in other words, or remove it.',
      notUnderstood,
    )
  }

  const conditions: Condition[] = []
  const withoutPeriod: string[] = []
  const lower = brief.toLocaleLowerCase('tr')
  const cities = CITIES.filter(
    (city) =>
      lower.includes(city.toLocaleLowerCase('tr')) ||
      brief.toLowerCase().includes(city.replace('İ', 'I').toLowerCase()),
  )
  if (cities.length > 0) conditions.push({ type: 'city', cities })

  const days = Number(PERIOD.exec(brief)?.[1])
  function addPeriod(type: 'added_to_cart' | 'purchased' | 'not_purchased', pattern: RegExp) {
    const quote = pattern.exec(brief)?.[0]
    if (!quote) return
    if (days) conditions.push({ type, days })
    else withoutPeriod.push(quote)
  }
  addPeriod('added_to_cart', CART)
  // Over all time, so these two need no period.
  if (!days && NEVER_PURCHASED.test(brief)) {
    conditions.push({ type: 'purchase_count', comparison: 'exactly', count: 0 })
  } else if (!days && PURCHASED_BEFORE.test(brief)) {
    conditions.push({ type: 'purchase_count', comparison: 'at_least', count: 1 })
  } else if (NOT_PURCHASED.test(brief)) addPeriod('not_purchased', NOT_PURCHASED)
  else addPeriod('purchased', PURCHASED)
  if (withoutPeriod.length > 0) {
    return stop(
      'missing_period',
      'The brief does not give an exact period for the audience. Write one next to it, for example "in the last 30 days".',
      withoutPeriod,
    )
  }

  const spend = SPEND.exec(brief) ?? SPEND_TR.exec(brief)
  if (spend && !spend[2]) {
    return stop(
      'missing_currency',
      'The brief gives an amount for the audience without a currency. Write it in Turkish lira, for example "500 TL".',
      [spend[0]],
    )
  }
  const count = PURCHASE_COUNT.exec(brief)
  const withoutComparison: string[] = []
  for (const match of [count, spend]) {
    if (!match) continue
    const comparison = comparisonOf(brief, match)
    const value = Number(match[1])
    if (!comparison) withoutComparison.push(match[0])
    else if (match === count) conditions.push({ type: 'purchase_count', comparison, count: value })
    else conditions.push({ type: 'total_spend', comparison, amount_minor: value * 100 })
  }
  if (withoutComparison.length > 0) {
    return stop(
      'missing_comparison',
      'The brief gives a number but does not say how to compare it. Write "at least" or "exactly" before it, whichever you mean.',
      withoutComparison,
    )
  }

  if (conditions.length === 0 && !/everyone|all customers|herkes|tüm müşteri/i.test(brief)) {
    return stop('missing_audience', 'The brief does not say who should get the campaign.', [])
  }
  return { conditions, problem: null }
}

const BEFORE: [Comparison, RegExp][] = [
  ['at_least', /(?:at least|en az)\s*$/i],
  ['at_most', /(?:at most|up to|en fazla)\s*$/i],
  ['more_than', /(?:more than|over)\s*$/i],
  ['less_than', /(?:less than|fewer than|under)\s*$/i],
  ['exactly', /(?:exactly|tam)\s*$/i],
]
const AFTER: [Comparison, RegExp][] = [
  ['more_than', /^\s*(?:tl|lira)?(?:'\S+ fazla|\s+üst|\s+üzeri)/i],
  ['less_than', /^\s*(?:tl|lira)?(?:'\S+ az|\s+alt)/i],
  ['at_least', /^\s*(?:tl|lira)?\s+or more/i],
  ['at_most', /^\s*(?:tl|lira)?\s+or (?:less|fewer)/i],
]

function comparisonOf(brief: string, match: RegExpExecArray): Comparison | undefined {
  const number = match[1]!
  const start = match.index + match[0].indexOf(number)
  const before = brief.slice(0, start)
  const after = brief.slice(start + number.length)
  return (
    BEFORE.find(([, pattern]) => pattern.test(before)) ??
    AFTER.find(([, pattern]) => pattern.test(after))
  )?.[0]
}

function stop(kind: Problem['kind'], message: string, conditions: string[]): Audience {
  return { conditions: null, problem: problem(kind, message, conditions) }
}

function problem(kind: Problem['kind'], message: string, conditions: string[]): Problem {
  return { kind, message, conditions, can_retry: false }
}
