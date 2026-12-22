// The structure of every page (docs/architecture/web/design.md): each page has a brief; each page that is drawn has one h1, headings
// in order, buttons that have names, at most one primary button in its header, the focal point its brief names, and none of the words
// the application does not use.
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import type { ComponentType } from "react";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import words from "../../gates/words.json";
import { memberSession } from "../access/memberSession.ts";
import { App } from "../app/App.tsx";
import { Params } from "../app/router.ts";
import { PipelinesList } from "../pipelines/PipelinesList.tsx";
import { pipelineSamplePages } from "../pipelines/pages.ts";
import { RunPage } from "../pipelines/RunPage.tsx";
import { ServerPipeline } from "../pipelines/ServerPipeline.tsx";
import { ProductPage } from "../projects/ProductPage.tsx";
import { ProjectPage } from "../projects/ProjectPage.tsx";
import { ProjectsList } from "../projects/ProjectsList.tsx";
import { projectSamplePages } from "../projects/pages.ts";
import { repositorySamplePages } from "../repositories/pages.ts";
import { RepositoriesList } from "../repositories/RepositoriesList.tsx";
import { RepositoryPage } from "../repositories/RepositoryPage.tsx";
import { installSampleServer } from "../sample/server.ts";
import { briefs } from "./briefs.ts";
import { pages } from "./core.ts";
import { Home } from "./Home.tsx";
import { DeployKeys } from "./keys/DeployKeys.tsx";
import { SshKeys } from "./keys/SshKeys.tsx";
import { Downloads } from "./learn/Downloads.tsx";
import { Learn } from "./learn/Learn.tsx";
import { learnSamplePages } from "./learn/pages.ts";
import { Settings } from "./Settings.tsx";
import { Stations } from "./stations/Stations.tsx";
import { Tokens } from "./tokens/Tokens.tsx";

const all = [...pages, ...projectSamplePages, ...repositorySamplePages, ...pipelineSamplePages, ...learnSamplePages];

describe("the brief of every page", () => {
  it("exists for every routed page, with three questions, and for no page that is not routed", () => {
    const paths = new Set(all.map((p) => p.path));
    for (const p of paths) {
      const b = briefs[p];
      expect(b, `the page ${p} has no brief`).toBeDefined();
      expect(b?.questions).toHaveLength(3);
      expect(b?.questions.every((q) => q.trim() !== "")).toBe(true);
      expect(b?.audience.trim()).not.toBe("");
      expect(b?.focal.trim()).not.toBe("");
    }
    expect(Object.keys(briefs).filter((k) => !paths.has(k))).toEqual([]);
  });
});

type Case = { readonly path: string; readonly page: ComponentType; readonly params?: Record<string, string> };

const drawn: readonly Case[] = [
  { path: "/", page: Home },
  { path: "/repositories", page: RepositoriesList },
  { path: "/repositories/:repository", page: RepositoryPage, params: { repository: "checkout-api" } },
  { path: "/pipelines", page: PipelinesList },
  { path: "/pipelines/:pipeline", page: ServerPipeline, params: { pipeline: "checkout-build" } },
  { path: "/pipelines/:pipeline/runs/:number", page: RunPage, params: { pipeline: "catalog-build", number: "98" } },
  { path: "/projects", page: ProjectsList },
  { path: "/projects/:project", page: ProjectPage, params: { project: "checkout" } },
  { path: "/products/:product", page: ProductPage, params: { product: "retail-apps" } },
  { path: "/learn", page: Learn },
  { path: "/downloads", page: Downloads },
  { path: "/settings", page: Settings },
  { path: "/account/ssh-keys", page: SshKeys },
  { path: "/account/tokens", page: Tokens },
  { path: "/deploy-keys", page: DeployKeys },
  { path: "/stations", page: Stations },
];

const realFetch = window.fetch;

beforeAll(async () => {
  vi.stubEnv("VITE_SAMPLE_DATA", "1");
  installSampleServer();
  await memberSession.read();
});

afterEach(() => {
  cleanup();
});

function nameOf(el: Element): string {
  return (el.getAttribute("aria-label") ?? el.textContent ?? "").trim();
}

describe("entrances", () => {
  it("are only the pages that let a person in, which the browser gate walks signed out", () => {
    const entrances = Object.entries(briefs)
      .filter(([, b]) => b.kind === "entrance")
      .map(([path]) => path)
      .sort();
    expect(entrances).toEqual([
      "/join",
      "/organization/sign-in",
      "/recover",
      "/register",
      "/setup",
      "/sign-in",
      "/sign-in/return/:organization/:connection",
    ]);
  });
});

describe("the structure of each page that is drawn", () => {
  for (const c of drawn) {
    it(`${c.path}: one h1, headings in order, named buttons, one primary action, its focal point and its words`, async () => {
      const brief = briefs[c.path];
      if (brief === undefined) {
        throw new Error(`the page ${c.path} has no brief`);
      }
      const Page = c.page;
      const { container } = render(
        <Params value={c.params ?? {}}>
          <Page />
        </Params>,
      );
      await screen.findByRole("heading", { level: 1 }, { timeout: 8000 });
      await waitFor(() => expect(container.querySelector(".state.loading")).toBeNull(), { timeout: 8000 });
      await waitFor(() => expect(container.querySelector(brief.focal)).not.toBeNull(), { timeout: 8000 });

      const levels = [...container.querySelectorAll("h1, h2, h3, h4, h5, h6")].map((h) => Number(h.tagName.slice(1)));
      expect(
        levels.filter((l) => l === 1),
        "exactly one h1",
      ).toHaveLength(1);
      expect(levels[0]).toBe(1);
      const skips = levels.filter((l, i) => i > 0 && l > (levels[i - 1] ?? 1) + 1);
      expect(skips, "a heading skips a level").toEqual([]);

      for (const b of container.querySelectorAll("button, [role='button']")) {
        expect(nameOf(b), "a button without a name").not.toBe("");
      }
      expect(
        container.querySelectorAll("header .button.primary").length,
        "more than one primary action",
      ).toBeLessThanOrEqual(1);
      const focals = brief.focal === "[data-focal]" ? container.querySelectorAll("[data-focal]").length : 1;
      expect(focals, "exactly one focal point").toBe(1);
      expect(
        container.querySelectorAll("[data-weight='focal']").length,
        "more than one element of focal weight",
      ).toBeLessThanOrEqual(1);

      const text = (container.textContent ?? "").toLowerCase();
      for (const w of words.banned.map((b) => atob(b))) {
        expect(text, `the word ${w}`).not.toMatch(new RegExp(`\\b${w}\\b`));
      }
    }, 20_000);
  }

  it("asks no page of a signed-in member for their Organization: not one has a box for its slug or a prompt for it", async () => {
    const asked = /Which Organization is this|Name your Organization|Open your Organization/;
    const memberPages = all.filter((p) => p.access === "member");
    expect(memberPages.length).toBeGreaterThan(8);
    for (const p of memberPages) {
      cleanup();
      window.history.replaceState(null, "", p.path.replace(":slug", "acme").replace(/:[a-z]+/g, "x"));
      const { container } = render(<App />);
      await waitFor(() => expect(container.querySelector("h1")).not.toBeNull(), { timeout: 8000 });
      await waitFor(() => expect(container.querySelector(".state.loading")).toBeNull(), { timeout: 8000 });
      expect(
        screen.queryByRole("textbox", { name: /organization|slug/i }),
        `a box for the slug on ${p.path}`,
      ).toBeNull();
      expect(container.textContent, `a prompt for the Organization on ${p.path}`).not.toMatch(asked);
      expect(screen.queryByRole("link", { name: "Sign in" }), `a way to sign in on ${p.path}`).toBeNull();
    }
  }, 120_000);

  it("restores what the sample server replaced", () => {
    window.fetch = realFetch;
    expect(window.fetch).toBe(realFetch);
  });
});
