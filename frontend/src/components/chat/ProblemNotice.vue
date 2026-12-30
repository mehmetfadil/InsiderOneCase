<script setup lang="ts">
import type { Problem } from '../../api/types'
import { problemPrefix, PROBLEM_TITLES } from '../../domain/labels'
import NoticeBox from '../ui/NoticeBox.vue'

defineProps<{
  problem: Problem
  /** Only the last message can still be acted on. */
  actionable: boolean
  canEditBrief: boolean
  busy: boolean
}>()
defineEmits<{ retry: []; editBrief: [] }>()
</script>

<template>
  <NoticeBox
    :tone="problem.can_retry ? 'danger' : 'warning'"
    :title="PROBLEM_TITLES[problem.kind]"
  >
    <p>{{ problem.message }}</p>
    <ul v-if="problem.conditions.length">
      <li v-for="condition in problem.conditions" :key="condition">
        {{ problemPrefix(problem.kind) }}: <strong>{{ condition }}</strong>
      </li>
    </ul>
    <p
      v-if="problem.kind === 'unsupported_condition' || problem.kind === 'not_understood'"
      class="supported"
    >
      An audience can use city, days since adding to cart or buying, number of purchases, and total
      spend in Turkish lira.
    </p>
    <template v-if="actionable && (problem.can_retry || canEditBrief)" #actions>
      <button
        v-if="problem.can_retry"
        class="button"
        type="button"
        :disabled="busy"
        @click="$emit('retry')"
      >
        Try again
      </button>
      <button v-if="canEditBrief" class="button" type="button" @click="$emit('editBrief')">
        Edit brief
      </button>
    </template>
  </NoticeBox>
</template>

<style scoped>
.supported {
  color: var(--ink-soft);
}
</style>
