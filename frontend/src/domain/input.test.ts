import { expect, it } from 'vitest'

import { canSubmit, INPUT_LIMIT, lengthHint } from './input'

it('accepts a text up to the limit, counted in characters like the backend', () => {
  expect(canSubmit(' \n')).toBe(false)
  expect(canSubmit('😀'.repeat(INPUT_LIMIT))).toBe(true)
  expect(canSubmit('a'.repeat(INPUT_LIMIT + 1))).toBe(false)
})

it('shows the length only near the limit', () => {
  expect(lengthHint('a'.repeat(3600))).toBeNull()
  expect(lengthHint('a'.repeat(4000))).toBe('4,000 of 4,000 characters')
  expect(lengthHint('a'.repeat(4001))).toBe(
    '4,001 of 4,000 characters. Shorten the text to send it.',
  )
})
