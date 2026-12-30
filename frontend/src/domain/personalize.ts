import type { MessageTexts, Recipient } from '../api/types'

export const SMS_LIMIT = 160
export const EMAIL_SUBJECT_LIMIT = 80

const VARIABLES = ['first_name', 'last_name', 'city'] as const
type Variable = (typeof VARIABLES)[number]

const PLACEHOLDER = /\{\{(.*?)\}\}/gs

function isVariable(name: string): name is Variable {
  return (VARIABLES as readonly string[]).includes(name)
}

/** The text as this person gets it. Unknown variables stay as they are. */
export function personalize(text: string, recipient: Recipient): string {
  return text.replace(PLACEHOLDER, (whole, name: string) =>
    isVariable(name) ? recipient[name] : whole,
  )
}

/** Unicode characters, so that an emoji counts as one, like in Go's utf8.RuneCountInString. */
export function characterCount(text: string): number {
  return [...text].length
}

export function hasVariables(text: string): boolean {
  return [...text.matchAll(PLACEHOLDER)].some(([, name = '']) => isVariable(name))
}

/** Every distinct `{{...}}` that would reach people as it is. */
export function unknownVariables(texts: MessageTexts): string[] {
  const found = [texts.sms, texts.email_subject, texts.email_body]
    .flatMap((text) => [...text.matchAll(PLACEHOLDER)])
    .filter(([, name = '']) => !isVariable(name))
    .map(([whole]) => whole)
  return [...new Set(found)]
}

/** Length of the longest filled-in text, given who gets the longest one. */
export function longestCount(text: string, longest: Recipient | null): number {
  return characterCount(longest ? personalize(text, longest) : text)
}

export interface FilledText {
  recipient: Recipient
  text: string
  count: number
}

/** The people who are still over the limit with this text, with what they would get. */
export function overLimit(text: string, recipients: Recipient[], limit: number): FilledText[] {
  return recipients
    .map((recipient) => {
      const filled = personalize(text, recipient)
      return { recipient, text: filled, count: characterCount(filled) }
    })
    .filter(({ count }) => count > limit)
}
