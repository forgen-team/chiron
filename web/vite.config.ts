import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The build lands in internal/webui/dist and is embedded into the Go binary.
// `npm run dev` proxies /v1 to a running `chiron --no-browser` on :4720
// (override with CHIRON_DEV_API, e.g. http://127.0.0.1:4721).
const root = fileURLToPath(new URL(".", import.meta.url));

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: { "@": root },
  },
  build: {
    outDir: fileURLToPath(new URL("../internal/webui/dist", import.meta.url)),
    // Keep dist/.gitkeep (go:embed needs the directory); the Makefile clears old files.
    emptyOutDir: false,
    // The app is one bundle read from this computer (embedded in the binary), not downloaded,
    // so the 500 kB web-download warning only looked like a failed first build.
    chunkSizeWarningLimit: 2000,
  },
  server: {
    port: 5174,
    proxy: { "/v1": process.env.CHIRON_DEV_API ?? "http://127.0.0.1:4720" },
  },
});
