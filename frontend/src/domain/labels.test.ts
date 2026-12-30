import { expect, it } from 'vitest'

import type { Comparison, Condition, Problem } from '../api/types'
import {
  conditionLabels,
  isAboutConditions,
  problemPrefix,
  PROBLEM_TITLES,
  reasonLabel,
} from './labels'

const count = (comparison: Comparison, value: number): Condition => ({
  type: 'purchase_count',
  comparison,
  count: value,
})
const spend = (comparison: Comparison, lira: number): Condition => ({
  type: 'total_spend',
  comparison,
  amount_minor: lira * 100,
})
const NEVER_BOUGHT = 'including people who never bought anything'

it('names every comparison', () => {
  expect(conditionLabels([count('more_than', 3)])).toEqual(['Made more than 3 purchases'])
  expect(conditionLabels([count('exactly', 1)])).toEqual(['Made exactly 1 purchase'])
  expect(conditionLabels([spend('at_least', 1500)])).toEqual(['Spent at least 1,500 TL in total'])
})

it('says in plain words whether someone ever bought anything', () => {
  expect(conditionLabels([count('exactly', 0)])).toEqual(['Never bought anything'])
  expect(conditionLabels([count('at_least', 1)])).toEqual(['Bought something before'])
  expect(conditionLabels([count('at_least', 2)])).toEqual(['Made at least 2 purchases'])
})

it.each([
  [count('less_than', 3), `Made fewer than 3 purchases, ${NEVER_BOUGHT}`],
  [count('at_most', 3), `Made at most 3 purchases, ${NEVER_BOUGHT}`],
  [spend('less_than', 500), `Spent less than 500 TL in total, ${NEVER_BOUGHT}`],
  [spend('at_most', 500), `Spent at most 500 TL in total, ${NEVER_BOUGHT}`],
])('says that an upper limit includes people who never bought anything', (condition, label) => {
  expect(conditionLabels([condition])).toEqual([label])
  expect(conditionLabels([{ type: 'not_purchased', days: 30 }, condition])[1]).toBe(label)
})

it.each<Condition>([
  { type: 'purchased', days: 30 },
  count('at_least', 1),
  count('exactly', 2),
  spend('more_than', 0),
])('does not say so if another condition requires a purchase', (other) => {
  expect(conditionLabels([count('at_most', 3), other])[0]).toBe('Made at most 3 purchases')
})

it('shows a calendar year as its first day', () => {
  expect(
    conditionLabels([
      { type: 'purchased', days: 364, year: 2026 },
      { type: 'not_purchased', days: 30 },
    ]),
  ).toEqual(['Bought something since 1 January 2026', 'Bought nothing in the last 30 days'])
})

it('does not call an unclear amount unsupported', () => {
  expect(PROBLEM_TITLES.unclear_amount).toBe('An amount is not clear')
  expect(problemPrefix('unclear_amount')).toBe('You wrote')
  expect(problemPrefix('unsupported_currency')).toBe('Not supported')
})

it('asks about words that were not understood without calling them unsupported', () => {
  expect(PROBLEM_TITLES.not_understood).toBe('This was not understood')
  expect(problemPrefix('not_understood')).toBe('You wrote')

  const problem: Problem = {
    kind: 'not_understood',
    message: '',
    conditions: ['loyal'],
    can_retry: false,
  }
  expect(isAboutConditions(problem, 'brief')).toBe(true)
  // A follow-up cannot change the audience.
  expect(isAboutConditions(problem, 'follow_up')).toBe(false)
})

it('names a wish that cannot be fulfilled without calling the brief wrong', () => {
  expect(PROBLEM_TITLES.unsupported_request).toBe('This cannot be done')
  expect(problemPrefix('unsupported_request')).toBe('Not supported')
  const problem: Problem = {
    kind: 'unsupported_request',
    message: '',
    conditions: ['only email'],
    can_retry: false,
  }
  expect(isAboutConditions(problem, 'brief')).toBe(false)
})

it('has a text for every reason of the delivery service', () => {
  for (const reason of [
    'retries_exhausted',
    'permanent_error',
    'outcome_unknown',
    'time_limit_reached',
    'invalid_message',
    'consent_withdrawn',
    'consent_withdrawn_outcome_unknown',
    'no_consent_record',
  ]) {
    expect(reasonLabel(reason)).not.toBe(reason.replaceAll('_', ' '))
  }
})
