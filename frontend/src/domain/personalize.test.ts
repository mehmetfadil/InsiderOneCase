import { describe, expect, it } from 'vitest'

import { ali, content, longName } from '../testing/builders'
import { characterCount, longestCount, overLimit, personalize, unknownVariables } from './personalize'

describe('personalize', () => {
  it('fills every known variable and leaves the others', () => {
    expect(personalize('{{first_name}} {{last_name}}, {{city}} {{coupon}}', ali)).toBe(
      'Ali Ak, İzmir {{coupon}}',
    )
  })

  it('does not treat a name with $& as a replacement pattern', () => {
    expect(personalize('{{first_name}}!', { ...ali, first_name: '$&' })).toBe('$&!')
  })
})

describe('limits after personalization', () => {
  it('counts characters, not UTF-16 units', () => {
    expect(characterCount('İyi 🎉')).toBe(5)
  })

  it('accepts exactly the limit and finds only the people above it', () => {
    const text = `{{first_name}}${'x'.repeat(157)}`
    expect(longestCount(text, ali)).toBe(160)
    const over = overLimit(text, [ali, longName], 160)
    expect(over.map(({ recipient }) => recipient)).toEqual([longName])
    expect(over[0]).toMatchObject({ count: 173, text: `Abdurrahman Gazi${'x'.repeat(157)}` })
  })
})

it('names each unknown variable once, also across lines', () => {
  const texts = content({ sms: '{{first_name}} {{indirim_1}}', email_body: '{{indirim_1}} {{a\nb}}' })
  expect(unknownVariables(texts)).toEqual(['{{indirim_1}}', '{{a\nb}}'])
})
