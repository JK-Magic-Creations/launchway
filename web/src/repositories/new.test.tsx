import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { asMember } from "../pages/testing.member.ts";
import { RepositoriesList } from "./RepositoriesList.tsx";

afterEach(() => {
  vi.unstubAllEnvs();
  cleanup();
  window.history.replaceState(null, "", "/");
});

const list = "/v1/organizations/acme/git/repositories";
const made = {
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70",
  name: "tools",
  visibility: "private",
  default_branch: "trunk",
  git_server: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a01",
  archived: false,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
};

async function open(routes: Readonly<Record<string, Reply>>) {
  window.history.replaceState(null, "", "/repositories");
  const sent = fakeServer({
    ...asMember,
    [`GET ${list}?limit=50`]: { status: 200, body: { items: [] } },
    ...routes,
  });
  await memberSession.read();
  render(<RepositoriesList />);
  await screen.findByRole("heading", { name: "No repositories yet" });
  return sent;
}

const fill = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

async function startNew() {
  fireEvent.click(screen.getByRole("button", { name: "New repository" }));
  await screen.findByRole("heading", { name: "New repository" });
}

const create = () => fireEvent.click(screen.getByRole("button", { name: "Create repository" }));

describe("a new repository", () => {
  it("is offered by the empty list too, and is made with its name and branch, then opened", async () => {
    const sent = await open({ [`POST ${list}`]: { status: 201, body: made } });
    fireEvent.click(screen.getByRole("button", { name: "Make the first repository" }));
    await screen.findByRole("heading", { name: "New repository" });
    fill("Name", "tools");
    fill("Default branch", " trunk ");
    create();
    await waitFor(() => expect(window.location.pathname).toBe("/repositories/tools"));
    const post = sent.find((s) => s.route === `POST ${list}`);
    expect(post?.body).toEqual({ name: "tools", default_branch: "trunk" });
    expect(sent.some((s) => s.route.includes("/visibility"))).toBe(false);
  });

  it("is refused at the field for a name the server would refuse, and sends nothing", async () => {
    const sent = await open({});
    await startNew();
    fill("Name", "my tools");
    create();
    expect(await screen.findByText(/no spaces or other marks/)).toBeTruthy();
    expect(sent.some((s) => s.route.startsWith("POST"))).toBe(false);
    fill("Name", "my-tools");
    expect(screen.queryByText(/no spaces or other marks/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("heading", { name: "New repository" })).toBeNull();
  });

  it("says what to do when the name is taken", async () => {
    await open({ [`POST ${list}`]: problem(409, "already_exists") });
    await startNew();
    fill("Name", "tools");
    create();
    expect(await screen.findByRole("heading", { name: "A repository already has this name" })).toBeTruthy();
  });

  it("sets another visibility after it is made", async () => {
    const sent = await open({
      [`POST ${list}`]: { status: 201, body: made },
      [`GET ${list}/tools`]: { status: 200, body: made, etag: '"v1"' },
      [`PUT ${list}/tools/visibility`]: { status: 200, body: { ...made, visibility: "public" } },
    });
    await startNew();
    fill("Name", "tools");
    fill("Visibility", "public");
    create();
    await waitFor(() => expect(window.location.pathname).toBe("/repositories/tools"));
    const set = sent.find((s) => s.route.endsWith("/tools/visibility"));
    expect(set?.body).toEqual({ visibility: "public" });
    // The version read: the server refuses "*".
    expect(set?.headers.get("If-Match")).toBe('"v1"');
  });

  it("says the repository was made and stayed private when the visibility is refused", async () => {
    await open({
      [`POST ${list}`]: { status: 201, body: made },
      [`GET ${list}/tools`]: { status: 200, body: made, etag: '"v1"' },
      [`PUT ${list}/tools/visibility`]: problem(403, "forbidden"),
    });
    await startNew();
    fill("Name", "tools");
    fill("Visibility", "internal");
    create();
    expect(await screen.findByText(/was made, and it is private/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "Open tools" }).getAttribute("href")).toBe("/repositories/tools");
  });
});
