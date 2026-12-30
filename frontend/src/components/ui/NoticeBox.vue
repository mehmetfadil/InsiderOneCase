<script setup lang="ts">
import AppIcon from './AppIcon.vue'

defineProps<{ tone: 'info' | 'warning' | 'danger'; title?: string }>()
</script>

<template>
  <div class="notice" :class="tone">
    <AppIcon :name="tone === 'info' ? 'info' : 'alert'" :size="18" />
    <div class="body">
      <p v-if="title" class="title">{{ title }}</p>
      <slot />
      <div v-if="$slots.actions" class="actions"><slot name="actions" /></div>
    </div>
  </div>
</template>

<style scoped>
.notice {
  display: flex;
  gap: 10px;
  padding: 12px 14px;
  border-radius: 12px;
  background: var(--bubble);
  font-size: 14px;
  overflow-wrap: anywhere;
}

.notice > svg {
  margin-top: 1px;
}

.warning {
  background: var(--warning-bg);
}

.warning > svg {
  color: var(--warning-ink);
}

.danger {
  background: var(--danger-bg);
}

.danger > svg {
  color: var(--danger-ink);
}

.body {
  display: grid;
  flex: 1;
  gap: 4px;
  min-width: 0;
}

.title {
  font-weight: 600;
}

.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
}

.actions :deep(.button:not(.primary)) {
  border-color: var(--border-strong);
}
</style>
