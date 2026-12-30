<script setup lang="ts">
import { computed } from 'vue'

import type { RetryInfo } from '../../api/types'
import { useNow } from '../../composables/useNow'
import { countdown } from '../../domain/labels'
import NoticeBox from '../ui/NoticeBox.vue'

const props = defineProps<{ retry: RetryInfo; busy: boolean }>()
defineEmits<{ retry: [] }>()

const now = useNow()
const timeLeft = computed(() => countdown(props.retry.next_attempt_at, now.value))
</script>

<template>
  <NoticeBox tone="warning" title="The last answer could not be used">
    <p>{{ retry.reason }}</p>
    <p>
      Retry {{ retry.attempt }} of {{ retry.max_attempts }} starts
      {{ timeLeft ? `in ${timeLeft}` : 'now' }}. You can leave this page, it continues without you.
    </p>
    <template #actions>
      <button class="button" type="button" :disabled="busy" @click="$emit('retry')">Try now</button>
    </template>
  </NoticeBox>
</template>
