import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';

// externals: host injects shared globals before the plugin script.
export default defineConfig({
  plugins: [vue()],
  build: {
    outDir: 'dist',
    rollupOptions: {
      external: ['vue', '@tokenflux/tokenrouter-plugin-sdk'],
      output: {
        entryFileNames: 'index.js',
        assetFileNames: '[name][extname]',
        globals: { vue: '__TR_VUE__', '@tokenflux/tokenrouter-plugin-sdk': '__TR_PLUGIN_SDK__' },
        format: 'iife',
      },
    },
  },
});
