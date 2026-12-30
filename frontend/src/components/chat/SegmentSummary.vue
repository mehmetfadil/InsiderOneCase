<script setup lang="ts">
import type { Segment } from '../../api/types'
import { conditionLabel, plural } from '../../domain/labels'

defineProps<{ segment: Segment }>()
</script>

<template>
  <section class="segment" aria-label="Audience">
    <p v-if="segment.everyone" class="lead">
      This campaign goes to <strong>everyone</strong>:
      {{ plural(segment.matched, 'person', 'people') }}.
    </p>
    <template v-else>
      <p class="lead">
        {{ plural(segment.matched, 'person matches', 'people match') }}
        {{ segment.conditions.length > 1 ? 'all of these conditions' : 'this condition' }}:
      </p>
      <ul>
        <li v-for="condition in segment.conditions" :key="condition.type">
          {{ conditionLabel(condition) }}
        </li>
      </ul>
    </template>
    <p class="consent">
      {{ plural(segment.recipients.sms, 'person', 'people') }} agreed to get SMS and
      {{ plural(segment.recipients.email, 'person', 'people') }} agreed to get email. Nobody else
      gets a message.
    </p>
  </section>
</template>

<style scoped>
.segment {
  display: grid;
  gap: 10px;
}

.lead {
  font-family: var(--serif);
  font-size: 17px;
  line-height: 1.6;
}

ul {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

li {
  padding: 5px 12px;
  border: 1px solid var(--border);
  border-radius: 8px;
  font-size: 14px;
}

.consent {
  color: var(--ink-soft);
  font-size: 14px;
}
</style>
