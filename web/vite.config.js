import { defineConfig } from 'vite';

// In development, `npm run dev` serves the UI and forwards API calls to the
// Rust server on port 8080.
const api = 'http://localhost:8080';

export default defineConfig({
  server: {
    proxy: { '/api': api, '/health': api, '/downloads': api },
  },
  build: {
    target: 'es2022',
    chunkSizeWarningLimit: 2500,
  },
});
