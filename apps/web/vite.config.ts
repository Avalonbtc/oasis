import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

const apiTarget = process.env.OASIS_API_PROXY || 'http://127.0.0.1:8080';

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: apiTarget,
        changeOrigin: true,
        ws: true,
      },
      '/downloads': apiTarget,
      '/mcp': apiTarget,
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) return undefined;
          if (id.includes('@xterm')) return 'xterm-vendor';
          if (
            id.includes('/react/') ||
            id.includes('\\react\\') ||
            id.includes('react-dom') ||
            id.includes('scheduler') ||
            id.includes('@tanstack')
          ) {
            return 'react-vendor';
          }
          return undefined;
        },
      },
    },
  },
});
