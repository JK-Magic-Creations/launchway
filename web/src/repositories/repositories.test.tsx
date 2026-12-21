import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession, rememberOrganization } from "../access/memberSession.ts";
import { fakeServer } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { BranchBar } from "../kit/BranchBar.tsx";
import { asMember } from "../pages/testing.member.ts";
import { repositoryAddress } from "./addresses.ts";
import { repositoryListPages, repositorySamplePages } from "./pages.ts";
import { RepositoriesList } from "./RepositoriesList.tsx";
import { RepositoryPage } from "./RepositoryPage.tsx";
import { sampleRepositories } from "./sample.ts";
import { repositoriesSource } from "./source.ts";

afterEach(() => {
  vi.unstubAllEnvs();
  cleanup();
});

const org = "/v1/organizations/acme";
const repo = (n: number, name: string, extra: object = {}) => ({
  id: `0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a${n}0`,
  name,
  visibility: "private",
  default_branch: "main",
  git_server: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a01",
  archived: false,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: new Date(Date.now() - 3_600_000).toISOString(),
  ...extra,
});

async function signedIn(items: readonly object[]) {
  fakeServer({ ...asMember, [`GET ${org}/git/repositories?limit=50`]: { status: 200, body: { items } } });
  await memberSession.read();
  rememberOrganization("acme");
}

describe("the flag and the pages", () => {
  it("has the list always, and a repository's page on real data unless the build shows sample data", () => {
    expect(repositoryListPages.map((p) => p.path)).toEqual(["/repositories"]);
    expect([...repositoryListPages, ...repositorySamplePages].map((p) => p.path)).toEqual([
      "/repositories",
      "/repositories/:repository",
    ]);
    expect(repositoriesSource()).toBeNull();
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    expect(repositoriesSource()).not.toBeNull();
    expect(repositoryAddress("a b", "branches", "x/y")).toBe("/repositories/a%20b?tab=branches&branch=x%2Fy");
    expect(repositoryAddress("a")).toBe("/repositories/a");
  });
});

describe("the repository list from the server's own operation", () => {
  it("lists repositories with their visibility, filters them, opens each by its name, and has no sample badge", async () => {
    await signedIn([repo(1, "payments"), repo(2, "old-thing", { archived: true, visibility: "public" })]);
    render(<RepositoriesList />);
    const list = await screen.findByRole("list", { name: "Repositories" });
    expect(within(list).getByText("payments")).toBeTruthy();
    expect(within(list).queryByText("old-thing")).toBeNull();
    expect(screen.queryByText("Sample data")).toBeNull();
    expect(within(list).getByRole("link").getAttribute("href")).toBe("/repositories/payments");
    fireEvent.click(screen.getByRole("button", { name: "Archived" }));
    expect(screen.getByText("old-thing")).toBeTruthy();
    expect(screen.getByText("Public")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^All/ }));
    fireEvent.change(screen.getByRole("searchbox", { name: "Filter by name" }), { target: { value: "zzz" } });
    expect(screen.getByRole("heading", { name: "No repository matches" })).toBeTruthy();
  });

  it("says there are none, and asks for the Organization when it is not known", async () => {
    await signedIn([]);
    render(<RepositoriesList />);
    expect(await screen.findByRole("heading", { name: "No repositories yet" })).toBeTruthy();
    cleanup();
    rememberOrganization(null);
    render(<RepositoriesList />);
    expect(screen.getByRole("heading", { name: "Name your Organization first" })).toBeTruthy();
  });

  it("adds the project and the latest pipeline, and links to the page, with sample data on", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    await signedIn([repo(1, "checkout-api")]);
    render(<RepositoriesList />);
    const link = await screen.findByRole("link", { name: /checkout-api/ });
    expect(link.getAttribute("href")).toBe("/repositories/checkout-api");
    expect(within(link).getByText("Checkout")).toBeTruthy();
    expect(within(link).getByText("Passed")).toBeTruthy();
    expect(screen.getByText("Sample data")).toBeTruthy();
  });
});

describe("the branch bar", () => {
  it("draws the same parts as a bar and as the cells of a row", async () => {
    const [first] = await sampleRepositories.repositories(new AbortController().signal);
    const view = first?.branches[1]?.view;
    if (view === undefined) {
      throw new Error("the sample has a second branch");
    }
    const { unmount } = render(<BranchBar view={view} as="bar" />);
    const bar = screen.getByRole("region", { name: "Status of feature/saved-carts" });
    expect(within(bar).getByText("85.1%")).toBeTruthy();
    expect(within(bar).getByText("fixes 1 high from main")).toBeTruthy();
    unmount();
    render(
      <table>
        <tbody>
          <tr>
            <BranchBar view={view} as="cells" />
          </tr>
        </tbody>
      </table>,
    );
    expect(screen.getAllByRole("cell")).toHaveLength(5);
    expect(screen.getByText("85.1%")).toBeTruthy();
  });
});

describe("a repository", () => {
  function open(tab?: "pulls" | "branches", branch?: string) {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    window.history.replaceState(null, "", repositoryAddress("checkout-api", tab ?? "code", branch));
    return render(
      <Params value={{ repository: "checkout-api" }}>
        <RepositoryPage />
      </Params>,
    );
  }

  it("shows Code: the branch bar, the files, the gates and the clone addresses", async () => {
    open();
    expect(await screen.findByRole("heading", { level: 1, name: "checkout-api" })).toBeTruthy();
    expect(screen.getByText("Sample data")).toBeTruthy();
    const bar = screen.getByRole("region", { name: "Status of main" });
    expect(within(bar).getByText("84.2%")).toBeTruthy();
    expect(within(bar).getByText("build and test")).toBeTruthy();
    expect(within(bar).getByText("deploy")).toBeTruthy();
    expect(screen.getByRole("list", { name: "Files on main" })).toBeTruthy();
    expect(within(screen.getByRole("list", { name: "Quality gates" })).getAllByText("Met")).toHaveLength(4);
    expect(screen.getByText("ssh://git@git.example.com/acme/checkout-api.git")).toBeTruthy();
    expect(
      screen.getAllByRole("link", { name: "Checkout" }).every((l) => l.getAttribute("href") === "/projects/checkout"),
    ).toBe(true);
  });

  it("makes everything follow the branch picked", async () => {
    open();
    await screen.findByRole("region", { name: "Status of main" });
    fireEvent.change(screen.getByRole("combobox", { name: "Branch" }), { target: { value: "feature/coupon-import" } });
    const bar = screen.getByRole("region", { name: "Status of feature/coupon-import" });
    expect(within(bar).getByText("Below the gate")).toBeTruthy();
    expect(within(bar).getByText("1 critical")).toBeTruthy();
    expect(screen.getByRole("list", { name: "Files on feature/coupon-import" })).toBeTruthy();
  });

  it("starts on the branch named in the address", async () => {
    open(undefined, "release/1.4");
    expect(await screen.findByRole("region", { name: "Status of release/1.4" })).toBeTruthy();
  });

  it("lists every branch with its status, and filters them", async () => {
    open("branches");
    const table = await screen.findByRole("table", { name: "Branches of checkout-api" });
    expect(within(table).getAllByRole("row")).toHaveLength(7);
    expect(within(table).getByText("2 behind · 7 ahead")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Stale" }));
    expect(within(table).getAllByRole("row")).toHaveLength(2);
    fireEvent.click(screen.getByRole("button", { name: /With findings/ }));
    expect(within(table).getAllByRole("row")).toHaveLength(5);
    fireEvent.change(screen.getByRole("searchbox", { name: "Filter branches" }), { target: { value: "saved" } });
    expect(within(table).getAllByRole("row")).toHaveLength(1);
  });

  it("answers, for each pull request, whether it can merge", async () => {
    open("pulls");
    const list = await screen.findByRole("list", { name: "Pull requests" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(3);
    expect(within(list).getByText("Blocked")).toBeTruthy();
    expect(within(list).getAllByText("Ready to merge").length).toBeGreaterThan(0);
    expect(within(list).getByText("Adds 1 critical")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Waiting on me/ }));
    expect(within(screen.getByRole("list", { name: "Pull requests" })).getAllByRole("listitem")).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "Merged" }));
    expect(screen.getByRole("heading", { name: "No pull request here" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^Open/ }));
    fireEvent.change(screen.getByRole("searchbox", { name: "Filter by title, author or branch" }), {
      target: { value: "rounding" },
    });
    expect(within(screen.getByRole("list", { name: "Pull requests" })).getAllByRole("listitem")).toHaveLength(1);
  });

  it("says so for a repository that does not exist, and without sample data", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    render(
      <Params value={{ repository: "nope" }}>
        <RepositoryPage />
      </Params>,
    );
    expect(await screen.findByRole("heading", { name: "No repository has this name" })).toBeTruthy();
    cleanup();
    vi.unstubAllEnvs();
    render(
      <Params value={{ repository: "checkout-api" }}>
        <RepositoryPage />
      </Params>,
    );
    await waitFor(() => expect(screen.getByRole("heading", { name: "No repository has this name" })).toBeTruthy());
  });
});

describe("a repository with one branch and no mirror", () => {
  it("shows Code without a mirror, with the default branch note and no change against main", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    window.history.replaceState(null, "", repositoryAddress("identity"));
    render(
      <Params value={{ repository: "identity" }}>
        <RepositoryPage />
      </Params>,
    );
    expect(await screen.findByRole("heading", { level: 1, name: "identity" })).toBeTruthy();
    expect(screen.getByText("The default branch: other branches are compared with it.")).toBeTruthy();
    expect(screen.getByText("Baseline")).toBeTruthy();
  });

  it("shows a repository that belongs to no project", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    window.history.replaceState(null, "", repositoryAddress("scratch-notes"));
    render(
      <Params value={{ repository: "scratch-notes" }}>
        <RepositoryPage />
      </Params>,
    );
    expect(await screen.findByRole("heading", { level: 1, name: "scratch-notes" })).toBeTruthy();
    expect(screen.getAllByText("None", { selector: "dd" }).length).toBeGreaterThan(0);
  });

  it("shows a branch that was not scanned and has no change recorded", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    window.history.replaceState(null, "", repositoryAddress("checkout-api", "code", "spike/offline-sync"));
    render(
      <Params value={{ repository: "checkout-api" }}>
        <RepositoryPage />
      </Params>,
    );
    const bar = await screen.findByRole("region", { name: "Status of spike/offline-sync" });
    expect(within(bar).getByText("Not scanned")).toBeTruthy();
    expect(within(bar).getByText("No run")).toBeTruthy();
    expect(within(bar).getByText("Not live")).toBeTruthy();
    expect(screen.getByText("96 behind · 14 ahead of main")).toBeTruthy();
  });
});
