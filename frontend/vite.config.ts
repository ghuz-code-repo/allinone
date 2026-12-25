import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In development Vite proxies /api to the backend: docker compose exposes it on 127.0.0.1:8081,
// `go run ./cmd/server` listens on :8080 — set API_TARGET=http://localhost:8080 for that case.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    fs: { allow: [".", "../docs"] }, // the staff manual shown in the app lives in docs/
    proxy: { "/api": process.env.API_TARGET ?? "http://localhost:8081" },
  },
});
