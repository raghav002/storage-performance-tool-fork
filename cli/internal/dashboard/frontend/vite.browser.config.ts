import { defineConfig } from "vite";
import application from "./vite.config";

// Browser-contract tests use source UI plus intercepted API responses. Removing
// the development proxy is a second barrier against contacting a real dashboard.
export default defineConfig({
  ...application,
  server: { ...application.server, proxy: {} },
});
