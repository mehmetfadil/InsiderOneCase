<script setup lang="ts">
import { nextTick, ref, useTemplateRef } from 'vue'

import { canSubmit } from '../../domain/input'
import AppIcon from '../ui/AppIcon.vue'
import GrowingTextarea from '../ui/GrowingTextarea.vue'
import LengthHint from '../ui/LengthHint.vue'

const props = defineProps<{ text: string; editable: boolean }>()
const emit = defineEmits<{ resend: [text: string] }>()

const editing = ref(false)
const newText = ref('')
const input = useTemplateRef('input')

async function edit() {
  newText.value = props.text
  editing.value = true
  await nextTick()
  input.value?.focus()
}
defineExpose({ edit })

function resend() {
  editing.value = false
  emit('resend', newText.value)
}
</script>

<template>
  <form v-if="editing && editable" class="editor" @submit.prevent="resend">
    <GrowingTextarea ref="input" v-model="newText" aria-label="Brief" @keydown.esc="editing = false" />
    <LengthHint :text="newText" />
    <p class="note">A changed brief gives you a new audience and new messages.</p>
    <div class="actions">
      <button class="button" type="button" @click="editing = false">Cancel</button>
      <button class="button primary" type="submit" :disabled="!canSubmit(newText)">
        Write a new draft
      </button>
    </div>
  </form>
  <div v-else class="message">
    <p class="bubble"><span class="visually-hidden">You wrote: </span>{{ text }}</p>
    <button v-if="editable" class="icon-button" type="button" title="Edit brief" @click="edit">
      <AppIcon name="edit" :size="18" />
      <span class="visually-hidden">Edit brief</span>
    </button>
  </div>
</template>

<style scoped>
.message {
  display: flex;
  flex-direction: row-reverse;
  align-items: center;
  gap: 4px;
}

.bubble {
  max-width: 85%;
  padding: 10px 16px;
  border-radius: 14px;
  background: var(--bubble);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.editor {
  display: grid;
  gap: 12px;
  padding: 14px 16px;
  border: 1px solid var(--border-strong);
  border-radius: 14px;
  background: var(--surface);
}

.note {
  color: var(--ink-soft);
  font-size: 13px;
}

.actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
