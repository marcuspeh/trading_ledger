import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// Dev-time proxy target. The browser's axios uses a relative URL, so
// requests to /ledger/* land here; Vite forwards them to the backend running
// on the host. The /ledger prefix is preserved (no rewrite).
// Override VITE_DEV_API_TARGET (shell or .env.*) to point at a different
// backend. Must be an absolute URL — http-proxy can't parse a relative path.
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const devTarget =
    (process.env.VITE_DEV_API_TARGET || env.VITE_DEV_API_TARGET || "http://localhost:8000").trim();

  return {
    plugins: [react()],
    server: {
      host: "0.0.0.0",
      port: 5173,
      proxy: {
        "/ledger": {
          target: devTarget,
          changeOrigin: true,
        },
      },
    },
    preview: {
      host: "0.0.0.0",
      port: 5173,
    },
    test: {
      environment: "jsdom",
      setupFiles: "./src/test/setup.ts",
    },
  };
});
