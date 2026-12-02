import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

// Dev: the page on :5173 proxies /api to the Hono server on :3000 (`bun run dev:server`).
export default defineConfig({
  plugins: [react()],
  server: { proxy: { "/api": `http://localhost:${process.env.PORT ?? 3000}` } },
})
