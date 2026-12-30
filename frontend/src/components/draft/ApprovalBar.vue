<script setup lang="ts">
import { ref } from 'vue'

import type { PerChannel } from '../../api/types'
import { plural } from '../../domain/labels'
import ConfirmDialog from '../ui/ConfirmDialog.vue'

defineProps<{ blockers: string[]; recipients: PerChannel; busy: boolean }>()
const emit = defineEmits<{ approve: []; regenerate: [] }>()

const confirming = ref(false)

function approve() {
  confirming.value = false
  emit('approve')
}
</script>

<template>
  <footer>
    <ul v-if="blockers.length" id="approval-blockers" aria-live="polite">
      <li v-for="blocker in blockers" :key="blocker">{{ blocker }}</li>
    </ul>
    <div class="actions">
      <button class="button" type="button" :disabled="busy" @click="emit('regenerate')">
        Regenerate
      </button>
      <button
        class="button primary"
        type="button"
        :disabled="busy || blockers.length > 0"
        :aria-describedby="blockers.length ? 'approval-blockers' : undefined"
        @click="confirming = true"
      >
        Approve and send
      </button>
    </div>
    <ConfirmDialog
      v-if="confirming"
      title="Send this campaign?"
      confirm-label="Approve and send"
      @confirm="approve"
      @cancel="confirming = false"
    >
      <dl>
        <div>
          <dt>SMS</dt>
          <dd>{{ plural(recipients.sms, 'message', 'messages') }}</dd>
        </div>
        <div>
          <dt>Email</dt>
          <dd>{{ plural(recipients.email, 'message', 'messages') }}</dd>
        </div>
      </dl>
      <p>
        Sending starts right away and cannot be stopped here. The audience and the messages are
        locked.
      </p>
    </ConfirmDialog>
  </footer>
</template>

<style scoped>
footer {
  display: grid;
  gap: 10px;
  padding: 12px 18px;
  border-top: 1px solid var(--border);
}

ul {
  color: var(--ink-soft);
  font-size: 14px;
}

.actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}

dl {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}

dl div {
  padding: 10px 14px;
  border: 1px solid var(--border);
  border-radius: 10px;
}

dd {
  color: var(--ink);
  font-size: 17px;
  font-weight: 600;
}
</style>
