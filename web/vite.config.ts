import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  base: "./",
  server: {
    port: 5173,
    proxy: {
      "/api": "http://127.0.0.1:4873",
      "/npm": "http://127.0.0.1:4873",
      "/pypi": "http://127.0.0.1:4873",
    },
  },
});
