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
  fakeServer({
    ...asMember,
    [`POST ${org}/pipelines/validate`]: { status: 200, body: { valid: true, problems: [] } },
    ...routes,
  });
  await memberSession.read();
  render(<LazyNewPipeline />);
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
});
