import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react()],
  // The app's security policy blocks data: links, so keep fonts as files.
  build: { assetsInlineLimit: 0, emptyOutDir: true },
})
