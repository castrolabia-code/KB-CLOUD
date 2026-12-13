import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import { fileURLToPath } from "node:url";

const packages = fileURLToPath(new URL("../../packages", import.meta.url));

// The panel is served by kbcloud-server from the same origin as the API, so
// there is no dev proxy: run `npm run watch` next to `kbcloud-server run`.
export default defineConfig({
  plugins: [svelte()],
  resolve: { alias: { $packages: packages } },
  build: {
    outDir: fileURLToPath(new URL("../server/internal/webui/dist", import.meta.url)),
    emptyOutDir: true,
    target: "es2022",
    assetsInlineLimit: 0, // CSP: no data: URIs
    sourcemap: false,
  },
});
