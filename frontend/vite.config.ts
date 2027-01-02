import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// Dev-time proxy target. The browser's axios uses the relative "/api" path
// (see src/api/client.ts) so requests land here; Vite strips "/api" and
// forwards the rest (e.g. /api/ledger/... -> /ledger/...) to the backend
// running on the host. Override VITE_DEV_API_TARGET (shell or .env.*) to
// point at a different backend. Must be an absolute URL — http-proxy can't
// parse a relative path.
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const devTarget =
    (process.env.VITE_DEV_API_TARGET || env.VITE_DEV_API_TARGET || "http://localhost:6313").trim();

  return {
    plugins: [react()],
    server: {
      host: "0.0.0.0",
      port: 5173,
      proxy: {
        "/api": {
          target: devTarget,
          changeOrigin: true,
          rewrite: (path) => path.replace(/^\/api/, ""),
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
