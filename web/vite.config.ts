import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Web client speaks directly to Edge at http://localhost:60420.
// CORS is handled by the Edge (DEV_ALLOWED_ORIGINS=http://localhost:5173).
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
  },
});
