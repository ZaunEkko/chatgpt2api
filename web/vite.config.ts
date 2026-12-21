import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
export default defineConfig({
  plugins: [react()],
  build: { assetsDir: 'static' },
  server: {
    host: '127.0.0.1',
    proxy: {
      '^/(api|v1|auth|assets|images|image-thumbnails|version|site|changelog|health)(/|$)':
        'http://127.0.0.1:18000',
    },
  },
})
