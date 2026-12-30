<script setup lang="ts">
import { useTemplateRef } from 'vue'

import { toSingleLine } from '../../domain/input'

defineOptions({ inheritAttrs: false })
const props = defineProps<{ singleLine?: boolean }>()
const model = defineModel<string>({ required: true })

const textarea = useTemplateRef('textarea')
defineExpose({ focus: () => textarea.value?.focus() })

/** Runs before the text reaches the model, however it got in: pasted, dropped or dictated. */
function removeLineBreaks() {
  const element = textarea.value!
  const text = toSingleLine(element.value)
  if (!props.singleLine || text === element.value) return
  const cursor = toSingleLine(element.value.slice(0, element.selectionStart)).length
  element.value = text
  element.setSelectionRange(cursor, cursor)
}

function onEnter(event: KeyboardEvent) {
  if (props.singleLine) event.preventDefault()
}
</script>

<template>
  <!-- An invisible copy of the text sets the height. -->
  <div
    class="growing"
    :data-text="model || $attrs.placeholder"
    @input.capture="removeLineBreaks"
    @keydown.enter="onEnter"
  >
    <textarea ref="textarea" v-model="model" v-bind="$attrs" rows="1" />
  </div>
</template>

<style scoped>
.growing {
  display: grid;
  min-width: 0;
}

.growing::after {
  content: attr(data-text) ' ';
  visibility: hidden;
}

.growing::after,
textarea {
  grid-area: 1 / 1;
  min-width: 0;
  padding: 0;
  border: 0;
  font: inherit;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

textarea {
  width: 100%;
  background: transparent;
  outline: none;
  overflow: hidden;
  resize: none;
}

textarea::placeholder {
  color: var(--ink-soft);
  opacity: 1;
}
</style>
