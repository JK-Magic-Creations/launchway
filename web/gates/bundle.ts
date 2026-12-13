// Builds the web application (or a fixture application) with its own configuration, into a directory of the caller's choice,
// and lists every module the bundle holds.
import path from "node:path";
import { build, type Plugin } from "vite";
import { webRoot } from "./lib.ts";

/** The outcome of a build: where it went, and the id of every module in the bundle. */
export type Built = { readonly dist: string; readonly modules: readonly string[] };

/** bundle builds the application at root (by default the web application, with web/vite.config.ts) into outDir. */
export async function bundle(outDir: string, root = webRoot): Promise<Built> {
  const modules: string[] = [];
  const recorder: Plugin = {
    name: "record-modules",
    generateBundle(_options, output) {
      for (const item of Object.values(output)) {
        if (item.type === "chunk") {
          modules.push(...Object.keys(item.modules));
        }
      }
    },
  };
  await build({
    root,
    configFile: root === webRoot ? path.join(webRoot, "vite.config.ts") : false,
    logLevel: "warn",
    plugins: [recorder],
    build: { outDir, emptyOutDir: true, sourcemap: false, modulePreload: { polyfill: false } },
  });
  return { dist: outDir, modules };
}
