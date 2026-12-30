import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

export default defineConfig(({ mode }) => {
  // The in-memory backend is used only when it is asked for: `npm run demo` or VITE_MOCK_API=true.
  if (mode === 'demo') process.env.VITE_MOCK_API = 'true'

  return {
    plugins: [vue()],
    server: {
      // The services check that Host and origin match. The short form, a plain URL, would
      // replace the Host of the browser.
      proxy: {
        '/api/tracking': { target: 'http://127.0.0.1:8082', changeOrigin: false },
        '/api': { target: 'http://127.0.0.1:8081', changeOrigin: false },
      },
    },
    test: { environment: 'happy-dom' },
  }
})
