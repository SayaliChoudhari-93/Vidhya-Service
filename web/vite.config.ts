import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In development the API runs on :8080 under /vidhyaservice; Vite proxies
// it so the browser sees one origin (no CORS, no token in URLs).
export default defineConfig({
  plugins: [react()],
  server: {
    port: 3000,
    proxy: { "/vidhyaservice": "http://localhost:8080" },
  },
  build: { sourcemap: false },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
    css: false,
  },
});
