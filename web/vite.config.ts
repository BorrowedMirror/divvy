/// <reference types="vitest/config" />
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, loadEnv } from "vite";

export default defineConfig(({ mode }) => ({
  plugins: [react(), tailwindcss()],
  resolve: { tsconfigPaths: true },
  clearScreen: false,
  server: {
    port: 5173,
    strictPort: true,
    watch: loadEnv(mode, ".", "DIVVY_DEV_POLL").DIVVY_DEV_POLL ? { usePolling: true, interval: 300 } : undefined,
  },
  envPrefix: ["VITE_"],
  build: { target: "es2022", sourcemap: true },
  test: {
    globals: true,
    environment: "jsdom",
    setupFiles: ["src/test/setup.ts"],
    coverage: {
      provider: "v8",
      reporter: ["text", "lcov", "json-summary"],
      include: ["src/**/*.{ts,tsx}"],
      exclude: ["src/bindings.ts", "src/main.tsx", "src/test/**", "src/**/*.d.ts"],
      thresholds: { lines: 80, statements: 80, functions: 80, branches: 70 },
    },
  },
}));
