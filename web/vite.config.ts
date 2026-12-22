// The build of the web application and the configuration of its unit tests. The build writes to bin/web/dist, outside the
// tree the gates read as source; it makes no source map and inlines nothing into index.html, so the content security policy
// (security-headers.json) needs no allowance for inline code.
import path from "node:path";
import { defineConfig } from "vitest/config";

const repo = path.resolve(import.meta.dirname, "..");

export default defineConfig({
  root: import.meta.dirname,
  base: "/",
  build: {
    outDir: path.join(repo, "bin", "web", "dist"),
    emptyOutDir: true,
    sourcemap: false,
    assetsInlineLimit: 0,
    modulePreload: { polyfill: false },
    target: "es2024",
    rolldownOptions: {
      output: {
        // Small files that several repository pages share travel together: a page stays inside its request budget.
        codeSplitting: {
          groups: [
            { name: "repo-shared", test: /src\/repositories\/(Failed|RefPicker|Clone)\.tsx$/ },
            { name: "repo-text", test: /src\/repositories\/(Markdown|highlight)\.(tsx?|css)$/ },
          ],
        },
      },
    },
  },
  test: {
    environment: "happy-dom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/testing.setup.ts"],
    restoreMocks: true,
    unstubGlobals: true,
    coverage: {
      provider: "v8",
      include: ["src/**/*.{ts,tsx}"],
      reportsDirectory: path.join(repo, "bin", "web", "coverage"),
      reporter: ["text-summary", "text"],
    },
  },
});
