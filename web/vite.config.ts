import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  base: "/app/",
  plugins: [react()],
  server: { port: 5174, proxy: { "/api": "http://127.0.0.1:8798", "/icon": "http://127.0.0.1:8798", "/static": "http://127.0.0.1:8798" } },
  build: { outDir: "dist", emptyOutDir: true },
});
