// The end-to-end tests of the sidebar, the Home dashboard, the Repositories pages the Applications pages the configuration routes and the change and incident pages (make web-e2e): Chromium drives a real server with demo
// data. Run through scripts/a11y-server.sh, which starts the server and sets LAUNCHWAY_A11Y_URL. Uses Node's own test
// runner and playwright-core, which the accessibility scans already depend on: no new framework.
import { spawnSync } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const r = spawnSync(process.execPath, ["--test", "--test-concurrency=1", "--test-timeout=120000", join(here, "home.spec.mjs"), join(here, "repositories.spec.mjs"), join(here, "pipelines.spec.mjs"), join(here, "applications.spec.mjs"), join(here, "history.spec.mjs"), join(here, "configuration.spec.mjs"), join(here, "changes.spec.mjs"), join(here, "projects.spec.mjs")], { stdio: "inherit", env: process.env });
process.exit(r.status ?? 1);
