/** The addresses of the Projects pages. */
export const projectsAddress = "/projects";

export function productAddress(id: string): string {
  return `/products/${encodeURIComponent(id)}`;
}

export type ProjectTab = "overview" | "components" | "pipelines" | "deployments" | "security" | "graph";

export const projectTabs: readonly ProjectTab[] = [
  "overview",
  "components",
  "pipelines",
  "deployments",
  "security",
  "graph",
];

export function projectAddress(id: string, tab: ProjectTab = "overview"): string {
  const base = `/projects/${encodeURIComponent(id)}`;
  return tab === "overview" ? base : `${base}?tab=${tab}`;
}
