import type { Page } from "../../app/define.ts";
import { Downloads } from "./Downloads.tsx";
import { Learn } from "./Learn.tsx";

/** Learn is always there for a person in an Organization: its lessons are shipped with the application and its progress is read from
 * the server. */
export const learnListPages: readonly Page[] = [
  {
    path: "/learn",
    title: "Learn",
    component: Learn,
    access: "member",
    nav: { label: "Learn", icon: "info", order: 70, foot: true },
  },
];

/** Downloads shows release files that no operation serves yet, so it is part of a build only with sample data on. */
export const learnSamplePages: readonly Page[] = [
  {
    path: "/downloads",
    title: "Downloads",
    component: Downloads,
    access: "member",
    nav: { label: "Downloads", icon: "layers", order: 71, foot: true },
  },
];
