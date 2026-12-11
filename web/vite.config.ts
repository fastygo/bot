import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

// `npm run dev`: the client on 127.0.0.1:5174 with every server path proxied to a running `bot serve`
// (BOT_URL, default http://127.0.0.1:18140), so the session cookie stays same-origin.
const target = process.env.BOT_URL ?? 'http://127.0.0.1:18140';
const proxy = Object.fromEntries(['/api', '/auth', '/healthz'].map((p) => [p, { target, changeOrigin: true }]));

export default defineConfig({
	plugins: [tailwindcss(), svelte()],
	build: { outDir: '../internal/webui/app', emptyOutDir: true, assetsDir: 'assets', sourcemap: false, chunkSizeWarningLimit: 900 },
	server: { host: '127.0.0.1', port: 5174, strictPort: true, proxy }
});
