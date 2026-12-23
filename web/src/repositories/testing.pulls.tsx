// For tests only: a repository with one pull request, as the server answers it, and the page opened on it.
import { fireEvent, render, screen } from "@testing-library/react";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { asMember, memberMe } from "../pages/testing.member.ts";
import { ServerRepository } from "./ServerRepository.tsx";

export const org = "/v1/organizations/acme";
export const base = `${org}/git/repositories/payments`;
export const sha = (c: string) => c.repeat(40);
export const ok = (body: unknown, status = 200, etag?: string): Reply => ({
  status,
  body,
  ...(etag === undefined ? {} : { etag }),
});
export const repository = (extra: object = {}) => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70",
  name: "payments",
  visibility: "private",
  default_branch: "main",
  archived: false,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
  ...extra,
});
export const pull = (extra: object = {}) => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80",
  number: 4,
  title: "Retry twice",
  body: "Why: the **bank** drops calls.",
  state: "open",
  draft: false,
  source_branch: "retry",
  target_branch: "main",
  head: sha("b"),
  base: sha("a"),
  merge_base: sha("a"),
  author: memberMe.member,
  author_kind: "person",
  revisions: 1,
  created_at: "2026-03-01T10:00:00Z",
  updated_at: "2026-03-01T10:00:00Z",
  ...extra,
});
export const commit = {
  id: sha("b"),
  subject: "Retry twice",
  author: "Ann",
  authored_at: "2026-03-01T10:00:00Z",
  committer: "Ann",
  committed_at: "2026-03-01T10:00:00Z",
  parents: [sha("a")],
};
export const changed = { path: "src/a.go", status: "M", additions: 2, deletions: 1, binary: false, owners: ["team"] };
export const changes = (extra: object = {}) => ({
  base: sha("a"),
  head: sha("b"),
  merge_base: sha("a"),
  ahead: 1,
  behind: 2,
  counts_bounded: false,
  commits: [commit],
  commits_truncated: false,
  files: [changed],
  files_truncated: false,
  additions: 2,
  deletions: 1,
  owners: { file: "OWNERS", present: true, complete: true, problems: [], all: ["team"] },
  ...extra,
});
export const list = `GET ${base}/pulls?state=open&limit=30`;
export const one = `GET ${base}/pulls/4`;
export const files = `GET ${base}/pulls/4/files`;
export const refs = (q: string) => `GET ${base}/refs?kind=branch&limit=100&q=${q}`;
export const branch = (name: string) => ({
  name,
  kind: "branch",
  is_default: name === "main",
  annotated: false,
  ahead: 0,
  behind: 0,
  counts_bounded: false,
  tip: { id: sha("a"), subject: "s", author: "Ann", authored_at: "2026-03-01T10:00:00Z" },
});
export const compare = (extra: object = {}) =>
  ok({
    base: sha("a"),
    head: sha("b"),
    ahead: 1,
    behind: 0,
    counts_bounded: false,
    commits: [commit],
    commits_truncated: false,
    files: [changed],
    files_truncated: false,
    additions: 2,
    deletions: 1,
    ...extra,
  });

export async function open(
  address: string,
  routes: Readonly<Record<string, Reply | readonly Reply[]>> = {},
  role = "owner",
) {
  window.history.replaceState(null, "", address);
  const sent = fakeServer({
    ...asMember,
    "GET /v1/access/member/me": ok({ ...memberMe, role }),
    [`GET ${base}`]: ok(repository()),
    [`GET ${base}/refs?kind=branch&limit=100`]: ok({ items: [branch("main")] }),
    [`GET ${base}/tree?last_commits=true`]: ok({
      commit: sha("a"),
      id: sha("c"),
      path: "",
      entries: [],
      truncated: false,
      last_bounded: false,
    }),
    [one]: ok(pull(), 200, '"v1"'),
    [files]: ok(changes()),
    ...routes,
  });
  await memberSession.read();
  render(
    <Params value={{ repository: "payments" }}>
      <ServerRepository />
    </Params>,
  );
  return sent;
}

export const press = async (name: string | RegExp) =>
  fireEvent.click(await screen.findByRole("button", { name }, { timeout: 3000 }));
export const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
