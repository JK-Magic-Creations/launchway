import { RepoSettings } from "./repo/RepoSettings";

// RepositoryPage is the settings of a hosted repository, in its sections: the old addresses for mirrors and for the
// imported history open the section of the same name.
export function RepositoryPage({ path, tab }: { path: string; tab: "settings" | "mirrors" | "history" }) {
  return <RepoSettings path={path} section={tab === "settings" ? undefined : tab === "mirrors" ? "mirroring" : "history"} />;
}
