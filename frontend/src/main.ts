import '@fontsource-variable/inter/wght.css'
import '@fontsource-variable/source-serif-4/wght.css'
import './styles/base.css'

import { createPinia } from 'pinia'
import { createApp } from 'vue'

import { createHttpClient } from './api/httpClient'
import { setApi } from './api/instance'
import App from './App.vue'
import { demoKey } from './demo'

const app = createApp(App).use(createPinia())

// Only this flag turns the demo on. A backend that does not answer never does. Without the
// flag, the build leaves the demo code out.
if (import.meta.env.VITE_MOCK_API === 'true') {
  const { createMockClient } = await import('./mock/mockClient')
  const { DEMO_BRIEFS } = await import('./mock/seed')
  const client = createMockClient()
  setApi(client)
  app.provide(demoKey, { briefs: DEMO_BRIEFS, setOnline: client.setOnline })
} else {
  setApi(createHttpClient())
}

app.mount('#app')
