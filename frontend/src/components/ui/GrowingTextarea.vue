<script setup lang="ts">
import { useTemplateRef } from 'vue'

defineOptions({ inheritAttrs: false })
const model = defineModel<string>({ required: true })

const textarea = useTemplateRef('textarea')
defineExpose({ focus: () => textarea.value?.focus() })
</script>

<template>
  <!-- An invisible copy of the text sets the height. -->
  <div class="growing" :data-text="model || $attrs.placeholder">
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
