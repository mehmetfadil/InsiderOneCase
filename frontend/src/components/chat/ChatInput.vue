<script setup lang="ts">
import { onMounted, useId, useTemplateRef } from 'vue'

import AppIcon from '../ui/AppIcon.vue'
import GrowingTextarea from '../ui/GrowingTextarea.vue'

const props = defineProps<{
  label: string
  placeholder: string
  /** Why nothing can be written now. Disables the input. */
  disabledHint?: string | null
  busy?: boolean
  large?: boolean
}>()
const emit = defineEmits<{ submit: [] }>()
const text = defineModel<string>({ required: true })

const id = useId()
const input = useTemplateRef('input')
onMounted(() => props.large && input.value?.focus())

function submit() {
  if (text.value.trim() && !props.busy && !props.disabledHint) emit('submit')
}

function onEnter(event: KeyboardEvent) {
  // Enter also confirms a suggestion of an input method.
  if (event.shiftKey || event.isComposing) return
  event.preventDefault()
  submit()
}
</script>

<template>
  <form class="box" :class="{ large, disabled: disabledHint }" @submit.prevent="submit">
    <label class="visually-hidden" :for="id">{{ label }}</label>
    <div class="scroll">
      <GrowingTextarea
        :id="id"
        ref="input"
        v-model="text"
        :placeholder="disabledHint ?? placeholder"
        :disabled="Boolean(disabledHint)"
        @keydown.enter="onEnter"
      />
    </div>
    <button
      class="send"
      type="submit"
      aria-label="Send"
      :disabled="!text.trim() || busy || Boolean(disabledHint)"
    >
      <AppIcon name="send" />
    </button>
  </form>
</template>

<style scoped>
.box {
  display: flex;
  align-items: flex-end;
  gap: 12px;
  padding: 12px 12px 12px 20px;
  border: 1px solid var(--border);
  border-radius: 20px;
  background: var(--surface);
  box-shadow: 0 4px 20px rgb(0 0 0 / 4%);
}

.box:focus-within {
  border-color: var(--border-strong);
}

.disabled {
  background: transparent;
  box-shadow: none;
}

.scroll {
  flex: 1;
  max-height: 40vh;
  min-width: 0;
  padding: 6px 0;
  overflow-y: auto;
}

.large .scroll {
  min-height: 84px;
}

.send {
  display: grid;
  flex: none;
  place-items: center;
  width: 36px;
  height: 36px;
  padding: 0;
  border: 0;
  border-radius: 10px;
  background: var(--accent);
  color: var(--on-accent);
}

.send:hover:not(:disabled) {
  background: var(--accent-hover);
}

.send:disabled {
  background: var(--waiting);
  color: var(--ink-soft);
}
</style>
