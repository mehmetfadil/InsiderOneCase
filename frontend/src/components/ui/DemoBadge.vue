<script setup lang="ts">
import { ref } from 'vue'

const emit = defineEmits<{ online: [value: boolean] }>()
const online = ref(true)

function toggle() {
  online.value = !online.value
  emit('online', online.value)
}
</script>

<template>
  <details>
    <summary>Demo data</summary>
    <div class="menu">
      <p>Everything here is invented and kept in memory. A reload starts over.</p>
      <button class="button" type="button" @click="toggle">
        {{ online ? 'Simulate a lost connection' : 'Restore the connection' }}
      </button>
    </div>
  </details>
</template>

<style scoped>
details {
  position: relative;
  flex: none;
  font-size: 13px;
}

summary {
  padding: 4px 12px;
  border: 1px dashed var(--border-strong);
  border-radius: 8px;
  background: var(--warning-bg);
  color: var(--warning-ink);
  font-weight: 600;
  list-style: none;
  cursor: pointer;
}

summary::-webkit-details-marker {
  display: none;
}

.menu {
  position: absolute;
  z-index: 2;
  top: calc(100% + 6px);
  right: 0;
  display: grid;
  gap: 10px;
  width: 250px;
  padding: 14px;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: var(--surface);
  box-shadow: 0 8px 24px rgb(0 0 0 / 12%);
}
</style>
