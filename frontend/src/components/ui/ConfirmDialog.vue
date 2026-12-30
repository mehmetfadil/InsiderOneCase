<script setup lang="ts">
import { onMounted, useId, useTemplateRef } from 'vue'

defineProps<{ title: string; confirmLabel: string }>()
const emit = defineEmits<{ confirm: []; cancel: [] }>()

const dialog = useTemplateRef('dialog')
const titleId = useId()

// Shown with v-if. A modal <dialog> traps the focus and closes on Escape by itself.
onMounted(() => dialog.value?.showModal())
</script>

<template>
  <dialog ref="dialog" :aria-labelledby="titleId" @cancel.prevent="emit('cancel')">
    <h2 :id="titleId">{{ title }}</h2>
    <div class="body"><slot /></div>
    <div class="actions">
      <button class="button" type="button" autofocus @click="emit('cancel')">Cancel</button>
      <button class="button primary" type="button" @click="emit('confirm')">
        {{ confirmLabel }}
      </button>
    </div>
  </dialog>
</template>

<style scoped>
dialog {
  width: min(440px, calc(100vw - 32px));
  margin: auto;
  padding: 24px;
  border: 1px solid var(--border);
  border-radius: 16px;
  background: var(--surface);
  color: var(--ink);
}

dialog::backdrop {
  background: rgb(20 20 19 / 45%);
}

h2 {
  font-size: 18px;
  font-weight: 600;
}

.body {
  display: grid;
  gap: 12px;
  margin: 10px 0 22px;
  color: var(--ink-soft);
  font-size: 14px;
}

.actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}
</style>
