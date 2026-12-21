import type { Page } from "../app/define.ts";
import { RepositoriesList } from "./RepositoriesList.tsx";
import { RepositoryPage } from "./RepositoryPage.tsx";

/** The repository list is the server's own and is always there for a person in an Organization. */
export const repositoryListPages: readonly Page[] = [
  {
    path: "/repositories",
    title: "Repositories",
    component: RepositoriesList,
    access: "member",
    nav: { label: "Repositories", icon: "repository", order: 30, covers: ["/repositories"] },
  },
];

/** A repository's page (Code, Pull requests, Branches) shows what the server has no operation for yet, so it is there only with
 * sample data on. */
export const repositorySamplePages: readonly Page[] = [
  { path: "/repositories/:repository", title: "Repository", component: RepositoryPage, access: "member" },
];
