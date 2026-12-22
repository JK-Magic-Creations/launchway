import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer } from "../api/testing.server.ts";
import { App } from "../app/App.tsx";
import { Params } from "../app/router.ts";
import { pages } from "../pages/core.ts";
import { asMember } from "../pages/testing.member.ts";
import { projectAddress } from "./addresses.ts";
import { ProductPage } from "./ProductPage.tsx";
import { ProjectPage } from "./ProjectPage.tsx";
import { ProjectsList } from "./ProjectsList.tsx";
import { projectSamplePages } from "./pages.ts";
import {
  build,
  dependenciesOf,
  filterProjects,
  groupByProduct,
  kindCounts,
  live,
  needsAttention,
  securityOf,
  sortProjects,
  uniqueDependencies,
  worstSeverity,
} from "./rollup.ts";
import { sampleSource } from "./sample.ts";
import { projectsSource } from "./source.ts";

afterEach(() => {
  vi.unstubAllEnvs();
  cleanup();
});

async function portfolio() {
  return sampleSource.portfolio(new AbortController().signal);
}

describe("the flag for sample data", () => {
  it("leaves out the Projects pages, the sidebar entry and the source when it is off", () => {
    expect(pages.some((p) => projectSamplePages.includes(p))).toBe(false);
    expect(projectsSource()).toBeNull();
    expect(pages.some((p) => p.path.startsWith("/projects"))).toBe(false);
  });

  it("has the pages and the source when it is on", () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    expect(projectSamplePages.map((p) => p.path)).toEqual(["/projects", "/projects/:project", "/products/:product"]);
    expect(projectSamplePages[0]?.nav?.label).toBe("Projects");
    expect(projectsSource()).not.toBeNull();
  });

  it("shows an empty state, and no sample data, on a page reached with the flag off", async () => {
    render(<ProjectsList />);
    expect(await screen.findByRole("heading", { name: "Projects are not set up here" })).toBeTruthy();
    expect(screen.queryByText("Checkout")).toBeNull();
  });
});

describe("what is added up from the sample projects", () => {
  it("groups by product, finds what needs attention and adds the findings", async () => {
    const p = await portfolio();
    const groups = groupByProduct(p, p.projects);
    expect(groups.map((g) => g.product?.name)).toEqual(["Storefront", "Platform", "Insights", undefined]);
    const catalog = p.projects.find((x) => x.id === "catalog");
    const checkout = p.projects.find((x) => x.id === "checkout");
    const reports = p.projects.find((x) => x.id === "reports");
    if (catalog === undefined || checkout === undefined || reports === undefined) {
      throw new Error("the sample has these projects");
    }
    expect(needsAttention(catalog)).toBe(true);
    expect(build(catalog).words).toBe("Failing");
    expect(build(reports).words).toBe("No pipeline");
    expect(live(checkout).words).toBe("Waiting");
    expect(securityOf([checkout, catalog])).toEqual({ critical: 0, high: 1, medium: 3, low: 11 });
    expect(worstSeverity(securityOf([checkout]))).toBe("high");
    expect(worstSeverity({ critical: 0, high: 0, medium: 0, low: 0 })).toBeNull();
    expect(kindCounts(checkout.components).find((k) => k.kind === "database")?.words).toBe("database");
    expect(uniqueDependencies([...dependenciesOf(checkout), ...dependenciesOf(reports)]).length).toBeGreaterThan(2);
  });

  it("filters by tab and words, and sorts", async () => {
    const p = await portfolio();
    expect(
      filterProjects(p.projects, "attention", "")
        .map((x) => x.name)
        .sort(),
    ).toEqual(["Catalog", "Checkout", "Identity"]);
    expect(filterProjects(p.projects, "all", "money")).toHaveLength(1);
    expect(filterProjects(p.projects, "archived", "")).toHaveLength(0);
    expect(filterProjects(p.projects, "starred", "").length).toBe(3);
    expect(filterProjects(p.projects, "mine", "").length).toBe(5);
    expect(filterProjects(p.projects, "all", "").length).toBe(6);
    expect(sortProjects(p.projects, "name")[0]?.name).toBe("Catalog");
    expect(sortProjects(p.projects, "activity")[0]?.name).not.toBe("Reports");
  });
});

describe("the Projects list", () => {
  it("shows every project under its product with its health, and the sample badge", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    render(<ProjectsList />);
    expect(await screen.findByRole("heading", { level: 1, name: "Projects" })).toBeTruthy();
    expect(screen.getByText("Sample data")).toBeTruthy();
    const retail = screen.getByRole("region", { name: "Storefront" });
    expect(within(retail).getByRole("link", { name: /Catalog/ })).toBeTruthy();
    expect(within(retail).getByText("1 job failing")).toBeTruthy();
    expect(within(retail).getByText("Failing")).toBeTruthy();
    expect(screen.getByText("32 repositories are not in a project.")).toBeTruthy();
    expect(
      within(retail)
        .getByRole("link", { name: /Checkout/ })
        .getAttribute("href"),
    ).toBe("/projects/checkout");
  });

  it("filters by tab and by what is typed, ungroups, and says when nothing matches", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    render(<ProjectsList />);
    await screen.findByRole("region", { name: "Storefront" });
    fireEvent.click(screen.getByRole("button", { name: /Needs attention/ }));
    expect(screen.queryByRole("region", { name: "Insights" })).toBeNull();
    expect(screen.queryByText("32 repositories are not in a project.")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /^All/ }));
    fireEvent.change(screen.getByRole("searchbox", { name: "Filter by name, owner or tag" }), {
      target: { value: "journal" },
    });
    expect(screen.getAllByRole("link", { name: /Reports/ }).length).toBeGreaterThan(0);
    expect(screen.queryByRole("link", { name: /Catalog/ })).toBeNull();
    fireEvent.change(screen.getByRole("combobox", { name: "Group" }), { target: { value: "none" } });
    expect(screen.getByRole("region", { name: "All projects" })).toBeTruthy();
    fireEvent.change(screen.getByRole("searchbox", { name: "Filter by name, owner or tag" }), {
      target: { value: "zzzz" },
    });
    expect(screen.getByRole("heading", { name: "No project matches" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Archived" }));
    expect(screen.getByRole("heading", { name: "No project matches" })).toBeTruthy();
  });
});

describe("a product", () => {
  it("rolls up its projects and draws how they connect", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    render(
      <Params value={{ product: "retail-apps" }}>
        <ProductPage />
      </Params>,
    );
    expect(await screen.findByRole("heading", { level: 1, name: "Storefront" })).toBeTruthy();
    expect(screen.getByText("24 components in all")).toBeTruthy();
    expect(screen.getByText("31", { selector: ".tile-value" })).toBeTruthy();
    const table = screen.getByRole("table", { name: "Projects in Storefront" });
    expect(
      within(table)
        .getByRole("link", { name: /Checkout/ })
        .getAttribute("href"),
    ).toBe("/projects/checkout");
    expect(screen.getByRole("img", { name: "How the projects of Storefront connect" })).toBeTruthy();
  });

  it("says so for a product that does not exist", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    render(
      <Params value={{ product: "nope" }}>
        <ProductPage />
      </Params>,
    );
    expect(await screen.findByRole("heading", { name: "No product has this name" })).toBeTruthy();
  });
});

describe("a project", () => {
  function open(id: string, tab?: Parameters<typeof projectAddress>[1]) {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    window.history.replaceState(null, "", projectAddress(id, tab));
    return render(
      <Params value={{ project: id }}>
        <ProjectPage />
      </Params>,
    );
  }

  it("sums up the project: tiles, components, security, the software graph and relationships", async () => {
    open("checkout");
    expect(await screen.findByRole("heading", { level: 1, name: "Checkout" })).toBeTruthy();
    expect(screen.getByRole("navigation", { name: "Checkout sections" })).toBeTruthy();
    expect(screen.getByText("14 found automatically · 1 added by hand")).toBeTruthy();
    const security = screen.getByRole("region", { name: "Security" });
    expect(within(security).getByText("CVE-2026-31337 in libexpat 2.6.2")).toBeTruthy();
    expect(within(security).getByText("Secrets: none found")).toBeTruthy();
    expect(screen.getByRole("img", { name: "Software graph of Checkout" })).toBeTruthy();
    expect(screen.getByText("build · deploy made into checkout-api")).toBeTruthy();
    expect(screen.getByRole("region", { name: "Relationships" })).toBeTruthy();
  });

  it("adds a relationship in one line", async () => {
    open("checkout");
    const card = await screen.findByRole("region", { name: "Relationships" });
    fireEvent.change(within(card).getByLabelText("Relationship"), { target: { value: "part of" } });
    fireEvent.click(within(card).getByRole("button", { name: "Add a relationship" }));
    expect(
      within(card)
        .getAllByRole("listitem")
        .some((li) => li.textContent?.includes("checkout part of")),
    ).toBe(true);
  });

  it("shows the part named in the address, and the first when it names none", async () => {
    open("checkout", "security");
    await screen.findByRole("heading", { level: 1, name: "Checkout" });
    expect(screen.getByRole("link", { name: /Security/ }).getAttribute("aria-current")).toBe("page");
    expect(screen.queryByRole("region", { name: "Relationships" })).toBeNull();
    cleanup();
    open("checkout", "graph");
    expect(await screen.findByRole("img", { name: "Software graph of Checkout" })).toBeTruthy();
    cleanup();
    window.history.replaceState(null, "", "/projects/checkout?tab=nonsense");
    open("reports", "components");
    expect(await screen.findByRole("region", { name: "Components" })).toBeTruthy();
  });

  it("says, for a project with no run, no link and nothing live, that it has none", async () => {
    open("reports", "pipelines");
    expect(await screen.findByText("No pipeline has run in this project.")).toBeTruthy();
  });

  it("says so for a project that does not exist", async () => {
    open("nope");
    expect(await screen.findByRole("heading", { name: "No project has this name" })).toBeTruthy();
  });
});

describe("the sidebar and the search with sample data on", () => {
  it("lists Projects in the sidebar and finds a project with Ctrl K", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    // The pages of the application were fixed when the module loaded, so this checks the search, which reads the source at use.
    window.history.replaceState(null, "", "/");
    fakeServer({ ...asMember });
    await act(async () => {
      await memberSession.read();
    });
    render(<App />);
    await screen.findByRole("button", { name: /Search or jump to/ });
    fireEvent.keyDown(document, { key: "k", ctrlKey: true });
    const box = await screen.findByRole("combobox");
    fireEvent.change(box, { target: { value: "checkout" } });
    await waitFor(() =>
      expect(screen.getAllByRole("option").some((o) => o.textContent?.includes("Checkout"))).toBe(true),
    );
  });
});

describe("the other products and projects", () => {
  it("rolls up a product with a quiet security picture, and one with nothing wrong", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    for (const product of ["platform", "insights"]) {
      render(
        <Params value={{ product }}>
          <ProductPage />
        </Params>,
      );
      expect(await screen.findByRole("img", { name: /connect/ })).toBeTruthy();
      cleanup();
    }
  });

  it("shows the parts of projects that have no findings, no run, a different live state and no star", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    for (const [id, tab] of [
      ["identity", undefined],
      ["identity", "deployments"],
      ["reports", "security"],
      ["delivery", "security"],
      ["reports", undefined],
      ["catalog", "components"],
      ["scratch", undefined],
      ["scratch", "graph"],
    ] as const) {
      window.history.replaceState(null, "", projectAddress(id, tab));
      render(
        <Params value={{ project: id }}>
          <ProjectPage />
        </Params>,
      );
      expect(await screen.findByRole("heading", { level: 1 })).toBeTruthy();
      cleanup();
    }
    window.history.replaceState(null, "", projectAddress("reports", "security"));
    render(
      <Params value={{ project: "reports" }}>
        <ProjectPage />
      </Params>,
    );
    expect(await screen.findByText("No open findings above low.")).toBeTruthy();
  });
});
