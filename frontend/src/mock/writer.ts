import type {
  Channel,
  ChangedValue,
  Condition,
  ContentChecks,
  LengthCheck,
  MessageTexts,
  Segment,
} from '../api/types'
import {
  characterCount,
  EMAIL_SUBJECT_LIMIT,
  overLimit,
  personalize,
  SMS_LIMIT,
} from '../domain/personalize'
import { readAudience } from './audience'
import { PEOPLE, type Person } from './people'

/** Stands in for the model and the backend checks: simple text matching, demo data only. */

const TURKISH = /[çğıöşüİ]|indirim|sepet|kampanya/i
const PERCENT = /%\s?\d+|\d+\s?%/g

/** Only for a brief without a problem, so that nothing is ever assumed. */
export function readSegment(brief: string): Segment {
  const { conditions, problem } = readAudience(brief)
  if (problem) throw new Error(problem.message)
  const matched = peopleIn(conditions)
  return {
    everyone: conditions.length === 0,
    conditions,
    matched: matched.length,
    recipients: {
      sms: matched.filter(({ sms }) => sms).length,
      email: matched.filter(({ email }) => email).length,
    },
  }
}

function peopleIn(conditions: Condition[]): Person[] {
  const cities = conditions.flatMap((condition) =>
    condition.type === 'city' ? condition.cities : [],
  )
  const others = conditions.filter(({ type }) => type !== 'city').length
  const share = 100 * 0.6 ** others
  return PEOPLE.filter(
    ({ city, bucket }) => (cities.length === 0 || cities.includes(city)) && bucket < share,
  )
}

export function writeMessages(brief: string): MessageTexts {
  const value = brief.match(PERCENT)?.at(-1)
  if (TURKISH.test(brief)) {
    const offer = value ? `${value} indirim` : 'özel fırsat'
    return {
      sms: `Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor! Alışverişini bugün tamamla, ${offer} senin olsun.`,
      email_subject: `{{first_name}}, sepetin için ${offer} hazır`,
      email_body: `Merhaba {{first_name}},\n\nSepetine eklediğin ürünler hâlâ seni bekliyor. Alışverişini tamamlaman için sana ${offer} ayırdık.\n\nSepetine dön, beğendiklerin tükenmeden siparişini ver.\n\nGörüşmek üzere!`,
    }
  }
  const offer = value ? `${value} off` : 'a special offer'
  if (!/cart/i.test(brief)) {
    return {
      sms: `Hi {{first_name}}, good news: ${offer} is waiting for you. Have a look before it ends.`,
      email_subject: `{{first_name}}, ${offer} for you`,
      email_body: `Hi {{first_name}},\n\nWe have good news for you: ${offer}.\n\nHave a look before it ends and pick your favourites.\n\nSee you soon!`,
    }
  }
  return {
    sms: `Hi {{first_name}}, the items in your cart are still waiting! Finish your order today and get ${offer}.`,
    email_subject: `{{first_name}}, ${offer} for the items in your cart`,
    email_body: `Hi {{first_name}},\n\nThe items you added to your cart are still there. Finish your order and get ${offer}.\n\nGo back to your cart before your favourites sell out.\n\nSee you soon!`,
  }
}

export function rewriteMessages(texts: MessageTexts, request: string, brief: string): MessageTexts {
  const value = brief.match(PERCENT)?.at(-1)
  const turkish = TURKISH.test(brief)
  if (/short|kısa/i.test(request)) {
    const offer = turkish ? `${value ?? 'özel'} indirim` : `${value ?? 'a special offer'} off`
    return {
      ...texts,
      sms: turkish
        ? `{{first_name}}, sepetin seni bekliyor. Bugün ${offer}!`
        : `{{first_name}}, your cart is waiting. Today ${offer}!`,
    }
  }
  return {
    ...texts,
    email_subject: turkish
      ? `Son bir hatırlatma: ${value ?? 'özel'} indirim seni bekliyor`
      : `One last reminder: ${value ?? 'a special offer'} is waiting for you`,
  }
}

export function checkContent(
  texts: MessageTexts,
  segment: Segment,
  brief: string,
): ContentChecks {
  const people = peopleIn(segment.conditions)
  return {
    sms: checkLength(texts.sms, people, 'sms', SMS_LIMIT),
    email_subject: checkLength(texts.email_subject, people, 'email', EMAIL_SUBJECT_LIMIT),
    changed_values: [
      ...changedValues('sms', texts.sms, brief),
      ...changedValues('email', texts.email_body, brief),
    ],
  }
}

function checkLength(
  text: string,
  people: Person[],
  channel: Channel,
  limit: number,
): LengthCheck {
  let longest: Person | null = null
  let longestCount = -1
  const receivers = people.filter((person) => person[channel])
  for (const person of receivers) {
    const count = characterCount(personalize(text, person))
    if (count > longestCount) {
      longest = person
      longestCount = count
    }
  }
  return {
    longest,
    over_limit: overLimit(text, receivers, limit).map(({ recipient }) => recipient),
  }
}

function changedValues(channel: Channel, text: string, brief: string): ChangedValue[] {
  const wanted = brief.match(PERCENT)?.at(-1)
  if (!wanted || text.includes(wanted)) return []
  return [{ channel, brief_value: wanted, text_value: text.match(PERCENT)?.[0] ?? null }]
}
