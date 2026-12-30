import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

export default defineConfig(({ mode }) => {
  // The in-memory backend is used only when it is asked for: `npm run demo` or VITE_MOCK_API=true.
  if (mode === 'demo') process.env.VITE_MOCK_API = 'true'

  return {
    plugins: [vue()],
    server: {
      // The browser talks to one origin, so the Host and origin checks of the services pass.
      proxy: {
        '/api/tracking': 'http://127.0.0.1:8082',
        '/api': 'http://127.0.0.1:8081',
      },
    },
    test: { environment: 'happy-dom' },
  }
})
