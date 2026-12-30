<script setup lang="ts">
import { canSubmit, lengthHint } from '../../domain/input'

defineProps<{ text: string }>()
</script>

<template>
  <p v-if="lengthHint(text)" class="hint" :class="{ over: !canSubmit(text) }">
    {{ lengthHint(text) }}
  </p>
</template>

<style scoped>
.hint {
  color: var(--ink-soft);
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}

.hint.over {
  color: var(--danger-ink);
}
</style>
