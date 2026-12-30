import { afterEach, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'

import GrowingTextarea from './GrowingTextarea.vue'

afterEach(() => (document.body.innerHTML = ''))

function mount(singleLine: boolean) {
  const text = ref('Hello')
  const updates = vi.fn((value: string) => (text.value = value))
  const root = document.body.appendChild(document.createElement('div'))
  createApp(() =>
    h(GrowingTextarea, { modelValue: text.value, 'onUpdate:modelValue': updates, singleLine }),
  ).mount(root)
  return { text, updates, textarea: root.querySelector('textarea')! }
}

async function put(textarea: HTMLTextAreaElement, value: string) {
  textarea.value = value
  textarea.dispatchEvent(new Event('input', { bubbles: true }))
  await nextTick()
}

function pressEnter(textarea: HTMLTextAreaElement) {
  const event = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })
  textarea.dispatchEvent(event)
  return event
}

it('takes no line break as a single line', async () => {
  const { text, updates, textarea } = mount(true)
  await put(textarea, 'Hello\nBcc: someone')
  expect(text.value).toBe('Hello Bcc: someone')
  expect(textarea.value).toBe('Hello Bcc: someone')
  expect(updates).toHaveBeenCalledOnce()
  expect(pressEnter(textarea).defaultPrevented).toBe(true)
})

it('keeps line breaks otherwise', async () => {
  const { text, textarea } = mount(false)
  await put(textarea, 'Hello\nyou')
  expect(text.value).toBe('Hello\nyou')
  expect(pressEnter(textarea).defaultPrevented).toBe(false)
})
