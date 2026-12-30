import { onScopeDispose, ref, type Ref } from 'vue'

const CAMPAIGN = /^#\/campaigns\/(\d+)$/

/** The open campaign lives in the URL, so reload and the back button work. Null: a new one. */
export function useRoute(): { campaignId: Ref<number | null>; go: (id: number | null) => void } {
  const read = () => {
    const id = CAMPAIGN.exec(location.hash)?.[1]
    return id ? Number(id) : null
  }
  const campaignId = ref(read())
  const onHashChange = () => (campaignId.value = read())
  addEventListener('hashchange', onHashChange)
  onScopeDispose(() => removeEventListener('hashchange', onHashChange))

  return {
    campaignId,
    go: (id) => (location.hash = id === null ? '#/' : `#/campaigns/${id}`),
  }
}
