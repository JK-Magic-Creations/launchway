export const repositoriesAddress = "/repositories";

export type RepositoryTab = "code" | "pulls" | "branches";

export const repositoryTabs: readonly RepositoryTab[] = ["code", "pulls", "branches"];

export function repositoryAddress(name: string, tab: RepositoryTab = "code", branch?: string): string {
  const base = `/repositories/${encodeURIComponent(name)}`;
  const query = new URLSearchParams();
  if (tab !== "code") {
    query.set("tab", tab);
  }
  if (branch !== undefined) {
    query.set("branch", branch);
  }
  const text = query.toString();
  return text === "" ? base : `${base}?${text}`;
}
