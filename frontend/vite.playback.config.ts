import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import path from 'node:path';
import { playbackAliases } from './src/playback/aliases.ts';

export default defineConfig({
  base: '/_strip-board/',
  publicDir: false,
  plugins: [react(), tailwindcss()],
  resolve: {alias: playbackAliases},
  build: {
    outDir: 'dist-playback-board',
    rollupOptions: {input: path.resolve(import.meta.dirname, 'playback-board.html')},
  },
});
