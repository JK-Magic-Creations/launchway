import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { LazyNewPipeline } from "../app/lazyPages.tsx";
import { asMember } from "../pages/testing.member.ts";
import { templates } from "./NewPipeline.tsx";
import { readRunway } from "./runway.ts";

afterEach(cleanup);

const org = "/v1/organizations/acme";
const list = `GET ${org}/git/repositories?limit=100`;
const repository = (name: string, extra: object = {}) => ({
  id: `id-${name}`,
  name,
  default_branch: "main",
  archived: false,
  ...extra,
});

async function open(routes: Readonly<Record<string, Reply | readonly Reply[]>>) {
  const sent = fakeServer({
    ...asMember,
    [`POST ${org}/pipelines/validate`]: { status: 200, body: { valid: true, problems: [] } },
    ...routes,
  });
  await memberSession.read();
  render(<LazyNewPipeline />);
  return sent;
}

const command = () => screen.getByText(/create-pipeline/).textContent?.replaceAll(" \\\n  ", " ");

describe("a new pipeline", () => {
  it("has templates the runway can draw", () => {
    for (const t of Object.values(templates)) {
      expect(readRunway(t.text).ok).toBe(true);
    }
  });

  it("writes it in the editor from a template, and gives the command where the address is not told", async () => {
    await open({
      [list]: {
        status: 200,
        body: {
          items: [
            repository("My_Shop", { clone_https: "https://git.example.com/acme/shop.git" }),
            repository("docs"),
            repository("old", { archived: true }),
          ],
        },
      },
    });
    expect(await screen.findByRole("region", { name: "Runway of my-shop" }, { timeout: 3000 })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Copy the file" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Commit the file and create the pipeline" })).toBeTruthy();
    expect(screen.queryByText(/create-pipeline/)).toBeNull();
    expect(screen.queryByRole("option", { name: "old" })).toBeNull();
    fireEvent.change(screen.getByLabelText("Repository"), { target: { value: "id-docs" } });
    expect(command()).toContain("--name docs --repository-url <clone address of the repository>");
    fireEvent.change(screen.getByLabelText("Start from"), { target: { value: "checks" } });
    expect(screen.getByRole("group", { name: "Together" })).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Pipeline name"), { target: { value: "Bad Name" } });
    expect(screen.getByText("Use lower-case letters, digits and hyphens.")).toBeTruthy();
    expect(screen.queryByText(/create-pipeline/)).toBeNull();
    fireEvent.change(screen.getByLabelText("Pipeline name"), { target: { value: "nightly" } });
    expect(command()).toContain("--name nightly");
  });

  it("asks for a repository first when there is none, and says why the list cannot be read", async () => {
    await open({ [list]: { status: 200, body: { items: [] } } });
    expect(await screen.findByRole("heading", { name: "There is no repository yet" })).toBeTruthy();
    cleanup();
    await open({ [list]: problem(403, "forbidden") });
    expect(await screen.findByText(/needs the git\.read permission/)).toBeTruthy();
  });

  const shop = {
    [list]: {
      status: 200,
      body: { items: [repository("shop", { clone_https: "https://git.example.com/acme/shop.git" })] },
    },
  };
  const blob = `GET ${org}/git/repositories/shop/blob?ref=main&path=.launchway%2Fpipelines%2Fshop.yaml`;
  const refs = `GET ${org}/git/repositories/shop/refs?kind=branch&q=main&limit=100`;
  const commits = `PUT ${org}/git/repositories/shop/commits`;
  const pipelines = `POST ${org}/pipelines`;
  const head = { status: 200, body: { items: [{ name: "main", tip: { id: "a".repeat(40) } }] } };
  const committed = (extra: object = {}) => ({
    status: 201,
    body: { commit: "c".repeat(40), branch: "main", base_moved: false, repeated: false, ...extra },
  });
  const made = { status: 201, body: { name: "shop" } };
  const held = { status: 200, body: { content: "other", id: "b".repeat(40), commit: "d".repeat(40) } };
  const conflict: Reply = {
    status: 409,
    body: {
      ...(problem(409, "conflict").body as object),
      violations: [{ pointer: "/changes/0", message: "there already" }],
    },
  };
  const press = async (name: string) => fireEvent.click(await screen.findByRole("button", { name }, { timeout: 3000 }));
  const both = "Commit the file and create the pipeline";
  const sentTo = (sent: { route: string; body: unknown; headers: Headers }[], route: string) =>
    sent.filter((r) => r.route === route);

  it("asks before another starting point replaces a changed text", async () => {
    await open(shop);
    fireEvent.click(await screen.findByRole("button", { name: "File" }, { timeout: 3000 }));
    const box = () => screen.getByLabelText("The file") as HTMLTextAreaElement;
    const choose = () => fireEvent.change(screen.getByLabelText("Start from"), { target: { value: "checks" } });
    fireEvent.change(box(), { target: { value: `# mine\n${box().value}` } });
    choose();
    fireEvent.click(screen.getByRole("button", { name: "Keep my text" }));
    expect(box().value).toContain("# mine");
    choose();
    fireEvent.click(screen.getByRole("button", { name: "Replace it" }));
    fireEvent.click(screen.getByRole("button", { name: "File" }));
    expect(box().value).not.toContain("# mine");
    expect(box().value).toContain("name: lint");
  });

  it("commits the file and creates the pipeline with one button, and says why no run started", async () => {
    const sent = await open({ ...shop, [refs]: head, [commits]: committed(), [pipelines]: made });
    await press(both);
    expect(await screen.findByText(/No run started: the pipeline did not exist/)).toBeTruthy();
    expect(sentTo(sent, commits)[0]?.body).toMatchObject({
      branch: "main",
      title: "shop: add the pipeline",
      base: "a".repeat(40),
      changes: [{ action: "add", path: ".launchway/pipelines/shop.yaml", text: templates.command.text }],
    });
    expect(sentTo(sent, pipelines)[0]?.body).toMatchObject({ name: "shop", repository_id: "id-shop" });
    expect(screen.getByRole("link", { name: "Open the pipeline" }).getAttribute("href")).toBe("/pipelines/shop");
    expect(screen.getByRole("link", { name: /^ccccccc/ })).toBeTruthy();
  });

  it("says what is done when the pipeline is not made, and offers only that", async () => {
    const sent = await open({
      ...shop,
      [refs]: head,
      [commits]: committed({ branch: "pipeline/shop", pull_request: { number: 4 } }),
      [pipelines]: [problem(403, "forbidden"), made],
    });
    await screen.findByRole("button", { name: both }, { timeout: 3000 });
    fireEvent.change(screen.getByLabelText("Where to commit"), { target: { value: "new" } });
    await press(both);
    expect(await screen.findByText(/needs the pipelines\.create permission/)).toBeTruthy();
    expect(
      screen
        .getAllByRole("status")
        .map((e) => e.textContent)
        .join(" "),
    ).toContain("is committed on pipeline/shop");
    expect(screen.queryByRole("button", { name: both })).toBeNull();
    await press("Create the pipeline");
    expect(await screen.findByText(/once the pull request is merged/i)).toBeTruthy();
    expect(screen.getByText(/Pull request #4/)).toBeTruthy();
    expect(sentTo(sent, commits)).toHaveLength(1);
    expect(sentTo(sent, commits)[0]?.body).toMatchObject({ new_branch: "pipeline/shop" });
  });

  it("tells of a file that is there already, and uses it or writes over it as asked", async () => {
    const sent = await open({ ...shop, [refs]: head, [commits]: conflict, [blob]: held, [pipelines]: made });
    await press(both);
    expect(await screen.findByText("Someone else changed this file")).toBeTruthy();
    expect(sentTo(sent, pipelines)).toHaveLength(0);
    await press("Use the file that is there");
    expect(await screen.findByRole("link", { name: "Open the pipeline" })).toBeTruthy();
    cleanup();
    const again = await open({
      ...shop,
      [refs]: head,
      [commits]: [conflict, committed()],
      [blob]: held,
      [pipelines]: made,
    });
    await press(both);
    await press("Keep mine");
    expect(await screen.findByRole("link", { name: "Open the pipeline" })).toBeTruthy();
    expect(sentTo(again, commits)[1]?.body).toMatchObject({
      base: "d".repeat(40),
      changes: [{ action: "update", blob: "b".repeat(40) }],
    });
  }, 15000);

  it("finds the file that is there where the server calls its adding a broken rule", async () => {
    await open({ ...shop, [refs]: head, [commits]: problem(422, "unprocessable"), [blob]: held, [pipelines]: made });
    await press(both);
    expect(await screen.findByText("Someone else changed this file")).toBeTruthy();
    cleanup();
    await open({ ...shop, [refs]: head, [commits]: problem(422, "unprocessable"), [blob]: problem(404, "not_found") });
    await press(both);
    expect(await screen.findByText("The server refused the commit")).toBeTruthy();
  }, 15000);

  it("asks which pool runs it where there are several, and names it", async () => {
    const pools = `GET ${org}/station-pools?limit=100`;
    const two = {
      status: 200,
      body: {
        items: [
          { id: "pool-a", name: "main" },
          { id: "pool-b", name: "arm" },
        ],
      },
    };
    const sent = await open({ ...shop, [pools]: two, [refs]: head, [commits]: committed(), [pipelines]: made });
    await screen.findByRole("button", { name: both }, { timeout: 3000 });
    fireEvent.change(screen.getByLabelText("Runs on the pool"), { target: { value: "pool-b" } });
    await press(both);
    expect(await screen.findByRole("link", { name: "Open the pipeline" })).toBeTruthy();
    expect(sentTo(sent, pipelines)[0]?.body).toMatchObject({ pool_id: "pool-b" });
  });

  it("says why nothing was committed, and takes a repository with no commit yet", async () => {
    const sent = await open({
      ...shop,
      [refs]: { status: 200, body: { items: [] } },
      [commits]: [problem(404, "not_found"), committed()],
      [pipelines]: made,
    });
    await press(both);
    expect(await screen.findByText("You may not save to this repository")).toBeTruthy();
    expect(sentTo(sent, pipelines)).toHaveLength(0);
    await press(both);
    expect(await screen.findByRole("link", { name: "Open the pipeline" })).toBeTruthy();
    expect(sentTo(sent, commits)[1]?.body).not.toHaveProperty("base");
  });
});
