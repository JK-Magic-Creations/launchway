import type { Page } from "../app/define.ts";
import { ProductPage } from "./ProductPage.tsx";
import { ProjectPage } from "./ProjectPage.tsx";
import { ProjectsList } from "./ProjectsList.tsx";

/** The pages of Projects: no operation of the server gives their content yet, so they are in a build only with sample data on, and with
 * them the sidebar's Projects entry. */
export const projectSamplePages: readonly Page[] = [
  {
    path: "/projects",
    title: "Projects",
    component: ProjectsList,
    access: "member",
    nav: { label: "Projects", icon: "folder", order: 20, covers: ["/products"] },
  },
  { path: "/projects/:project", title: "Project", component: ProjectPage, access: "member" },
  { path: "/products/:product", title: "Product", component: ProductPage, access: "member" },
];
