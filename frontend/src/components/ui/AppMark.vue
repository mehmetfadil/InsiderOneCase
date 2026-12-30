<script setup lang="ts">
defineProps<{ working?: boolean }>()
</script>

<template>
  <svg :class="{ working }" viewBox="0 0 24 24" aria-hidden="true">
    <path d="M4 18.5V7a3 3 0 0 1 3-3h10a3 3 0 0 1 3 3v6a3 3 0 0 1-3 3H8z" />
    <path class="line" d="M8.5 8.5h7M8.5 11.8h4" />
  </svg>
</template>

<style scoped>
svg {
  flex: none;
  width: 24px;
  height: 24px;
  fill: none;
  stroke: var(--accent);
  stroke-width: 2.2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.working .line {
  stroke-dasharray: 12;
  animation: write 1.4s ease-in-out infinite;
}

@keyframes write {
  from {
    stroke-dashoffset: 12;
  }
  60%,
  to {
    stroke-dashoffset: 0;
  }
}
</style>
