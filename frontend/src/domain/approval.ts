import type { Campaign, MessageTexts } from '../api/types'
import { currentDraft, currentSegment, isWorking } from './campaign'
import { toSingleLine } from './input'
import { EMAIL_SUBJECT_LIMIT, overLimit, SMS_LIMIT, unknownVariables } from './personalize'

/**
 * Why the draft cannot be approved, in words for the marketer. Empty if it can be.
 * The backend decides again; this only explains it before the click.
 */
export function approvalBlockers(
  campaign: Campaign,
  texts: MessageTexts,
  unsaved: boolean,
): string[] {
  const draft = currentDraft(campaign)
  if (campaign.status === 'approved' || !draft?.checks) return ['There is no draft to approve.']
  if (isWorking(campaign)) return ['New messages are being written.']

  const blockers: string[] = []
  const { sms, email_subject } = draft.checks
  const tooLong = [
    ['SMS', overLimit(texts.sms, sms.over_limit, SMS_LIMIT).length, SMS_LIMIT],
    [
      'email subject',
      overLimit(texts.email_subject, email_subject.over_limit, EMAIL_SUBJECT_LIMIT).length,
      EMAIL_SUBJECT_LIMIT,
    ],
  ] as const
  for (const [name, people, limit] of tooLong) {
    if (people > 0) {
      const who = people === 1 ? '1 person' : `${people.toLocaleString('en-US')} people`
      blockers.push(`The ${name} is over ${limit} characters for ${who}. Shorten it.`)
    }
  }

  const empty = [
    ['SMS', texts.sms],
    ['email subject', texts.email_subject],
    ['email body', texts.email_body],
  ].filter(([, text]) => text?.trim() === '')
  for (const [name] of empty) blockers.push(`The ${name} is empty.`)

  if (toSingleLine(texts.email_subject) !== texts.email_subject) {
    blockers.push('The email subject has a line break. Remove it.')
  }

  for (const variable of unknownVariables(texts)) {
    blockers.push(`${variable} is not a known variable. Remove it or correct it.`)
  }

  const recipients = currentSegment(campaign)?.recipients
  if (!recipients || recipients.sms + recipients.email === 0) {
    blockers.push('Nobody in this audience agreed to get messages.')
  }

  // The backend finds people who went over the limit only when the text is saved.
  if (blockers.length === 0 && unsaved) blockers.push('Checking your changes…')
  return blockers
}
