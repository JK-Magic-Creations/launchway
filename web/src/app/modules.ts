import { core } from "../pages/core.ts";
import { compose, type WebModule } from "./define.ts";

// Every module's web package, found when the application is built: one bundle, compiled in, and nothing loaded from anywhere
// at run time. A module adds its pages by exporting defineModule({ name, pages }) from modules/NAME/web/index.ts.
const found: Readonly<Record<string, WebModule>> = import.meta.glob<WebModule>("../../../modules/*/web/index.ts", {
  eager: true,
  import: "default",
});

/** Every page of the application: the core's first, then each module's, in the order of the modules' names (the order in
 * which the build finds them). */
export const pages = compose([core, ...Object.values(found)]);
