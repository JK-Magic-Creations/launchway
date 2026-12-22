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

/** The parts of a repository's address on real data: which screen, the ref (a branch, a tag or a commit id) and the directory or file
 * at it, and the commit read. A part left out is the default: the Code screen, the default branch, the root. */
export type RepositoryView = {
  readonly tab?: "code" | "branches" | "commits" | "compare" | "settings";
  readonly ref?: string;
  readonly path?: string;
  readonly file?: string;
  readonly commit?: string;
  /** The two refs compared. */
  readonly base?: string;
  readonly head?: string;
  /** How a file is shown, when not as the file's kind is shown by itself. */
  readonly as?: FileMode;
};

export type FileMode = "preview" | "code" | "blame" | "raw";
const fileModes: readonly string[] = ["preview", "code", "blame", "raw"];

/** viewAddress is the address of a repository's screen on real data. */
export function viewAddress(name: string, view: RepositoryView = {}): string {
  const base = `/repositories/${encodeURIComponent(name)}`;
  const query = new URLSearchParams();
  for (const [key, value] of [
    ["tab", view.tab === "code" ? undefined : view.tab],
    ["ref", view.ref],
    ["path", view.path],
    ["file", view.file],
    ["commit", view.commit],
    ["base", view.base],
    ["head", view.head],
    ["as", view.as],
  ] as const) {
    if (value !== undefined && value !== "") {
      query.set(key, value);
    }
  }
  const text = query.toString();
  return text === "" ? base : `${base}?${text}`;
}

/** viewOf reads the address's query back into a view; a tab it does not know is the Code screen. */
export function viewOf(query: URLSearchParams): RepositoryView {
  const tab = query.get("tab");
  const part = (key: string) => query.get(key) ?? undefined;
  const ref = part("ref");
  const path = part("path");
  const file = part("file");
  const commit = part("commit");
  const as = part("as");
  const base = part("base");
  const head = part("head");
  return {
    tab: tab === "branches" || tab === "commits" || tab === "compare" || tab === "settings" ? tab : "code",
    ...(ref === undefined ? {} : { ref }),
    ...(path === undefined ? {} : { path }),
    ...(file === undefined ? {} : { file }),
    ...(commit === undefined ? {} : { commit }),
    ...(base === undefined ? {} : { base }),
    ...(head === undefined ? {} : { head }),
    ...(as !== undefined && fileModes.includes(as) ? { as: as as FileMode } : {}),
  };
}
