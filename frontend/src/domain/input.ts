import { formatNumber } from './labels'
import { characterCount } from './personalize'

/** For a brief and for a follow-up. The backend refuses longer ones. */
export const INPUT_LIMIT = 4000

/** Everything that Unicode treats as the end of a line, like the backend. */
const LINE_BREAKS = /[\n\r\v\f\u0085\u2028\u2029]+/g

/** An email subject must not have a line break. */
export function toSingleLine(text: string): string {
  return text.replace(LINE_BREAKS, ' ')
}

export function canSubmit(text: string): boolean {
  return text.trim() !== '' && characterCount(text) <= INPUT_LIMIT
}

/** Nothing until the limit is close. A long text is never cut, so that the marketer decides. */
export function lengthHint(text: string): string | null {
  const count = characterCount(text)
  if (count <= INPUT_LIMIT * 0.9) return null
  const used = `${formatNumber(count)} of ${formatNumber(INPUT_LIMIT)} characters`
  return count > INPUT_LIMIT ? `${used}. Shorten the text to send it.` : used
}
