import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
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

  it("writes it in the editor from a template, and says the two steps to finish by hand", async () => {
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
    expect(screen.queryByRole("button", { name: /save/i })).toBeNull();
    expect(command()).toContain(
      "--name my-shop --repository-url https://git.example.com/acme/shop.git --repository-id id-My_Shop --definition-path .launchway/pipelines/my-shop.yaml --default-branch main",
    );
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
  const found = (content: string) => ({ status: 200, body: { content } });
  const look = () => fireEvent.click(screen.getByRole("button", { name: "Look for the file" }));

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

  it("creates the pipeline once the file is found in the repository", async () => {
    const sent = await open({
      ...shop,
      [blob]: [problem(404, "not_found"), found(templates.command.text)],
      [`POST ${org}/pipelines`]: [problem(403, "forbidden"), { status: 201, body: { name: "shop" } }],
    });
    await screen.findByRole("button", { name: "Look for the file" });
    look();
    expect(await screen.findByText("The file is not on main yet.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Create the pipeline" })).toBeNull();
    look();
    expect(await screen.findByText("The file is in the repository.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Create the pipeline" }));
    expect(await screen.findByText(/needs the pipelines\.create permission/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Create the pipeline" }));
    await waitFor(() => expect(window.location.pathname).toBe("/pipelines/shop"));
    const post = sent.filter((r) => r.route === `POST ${org}/pipelines`).at(-1);
    expect(post?.body).toMatchObject({ name: "shop", repository_id: "id-shop", default_branch: "main" });
    expect(post?.headers.get("Idempotency-Key")).toBeTruthy();
  });

  it("says when the file there is another one, and why it cannot be read", async () => {
    await open({ ...shop, [blob]: [found("other"), problem(403, "forbidden")] });
    await screen.findByRole("button", { name: "Look for the file" });
    look();
    expect(await screen.findByText(/differs from the text above/)).toBeTruthy();
    look();
    await waitFor(() => expect(screen.getByRole("alert")).toBeTruthy());
  });
});
