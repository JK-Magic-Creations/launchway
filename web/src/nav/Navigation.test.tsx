import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { me } from "../test/fixtures";
import { Breadcrumbs } from "./Navigation";
import { NO_FACTS, type Facts } from "./model";
import { TabBar } from "../shell/Route";
import { MainNav } from "../shell/MainNav";
import { SideNav } from "../shell/SideNav";

const ctx = (f: Partial<Facts> = {}, m = me()) => ({ me: m, facts: { ...NO_FACTS, ...f } });

describe("the sidebar", () => {
  const nav = (path = "/", f: Partial<Facts> = {}, over: Partial<{ collapsed: boolean; open: boolean }> = {}) =>
    render(<MainNav ctx={ctx(f)} me={me()} path={path} collapsed={over.collapsed ?? false} onCollapse={() => {}} open={over.open ?? false} onClose={() => {}} />);
  it("groups the areas in the order of a change's journey, and hides the pages that are not built", () => {
    nav();
    const names = screen.getAllByRole("link").map((a) => a.textContent?.replace(/\d+ waiting.*/, ""));
    expect(names).toEqual(["Launchway", "Tower", "Squadrons", "Repositories", "Pipelines", "Sorties", "Clearances", "Launches", "Depot", "Work", "Insights", "Activity", "Library", "Access", "Settings", "Flight school"]);
    expect(screen.queryByRole("link", { name: /Radar|Changes|Traffic/ })).toBeNull();
    expect(screen.getByText("Plan and measure")).toBeInTheDocument();
  });
  it("marks the current page, and says how many clearances wait on the person", () => {
    nav("/activity/approvals", { approvals: 2 });
    expect(screen.getByRole("link", { name: /Clearances/ })).toHaveAttribute("aria-current", "page");
    expect(screen.getByLabelText("2 waiting on you")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Sorties" })).not.toHaveAttribute("aria-current");
  });
  it("keeps every link named when folded to icons", () => {
    nav("/", {}, { collapsed: true });
    for (const a of screen.getAllByRole("link")) expect(a.textContent).not.toBe("");
    expect(screen.getByRole("button", { name: "Expand the menu" })).toHaveAttribute("aria-expanded", "false");
  });
  it("shows the person and the role at the bottom", () => {
    nav();
    expect(screen.getByText("Commander")).toBeInTheDocument();
  });
});

describe("the phone's bottom bar", () => {
  it("has the main places and the menu", () => {
    render(<TabBar ctx={ctx()} path="/" needs={0} onMenu={() => {}} />);
    expect(screen.getAllByRole("link").map((a) => a.textContent)).toEqual(["Tower", "Sorties", "Clearances", "Launches"]);
    expect(screen.getByRole("button", { name: "Menu" })).toBeInTheDocument();
  });
});

describe("the left column", () => {
  it("shows an area's pages with the current one marked", () => {
    render(<SideNav ctx={ctx({ applications: 1 })} area="deployments" path="/deployments/applications/x" />);
    expect(screen.getAllByRole("link").map((a) => a.textContent)).toEqual(["Overview", "Airfields", "Releases", "Applications"]);
    expect(screen.getByRole("link", { name: "Applications" })).toHaveAttribute("aria-current", "page");
  });
  it("does not offer the pages that are not built yet", () => {
    const { container } = render(<SideNav ctx={ctx()} area="traffic" path="/traffic/protection" />);
    expect(container).toBeEmptyDOMElement();
  });
  it("counts what waits for a decision on Activity", () => {
    render(<SideNav ctx={ctx({ approvals: 2 })} area="activity" path="/activity" />);
    expect(screen.getByLabelText("2 waiting")).toBeInTheDocument();
  });
  it("is not drawn for an area with a single page", () => {
    const { container } = render(<SideNav ctx={ctx()} area="projects" path="/projects" />);
    expect(container).toBeEmptyDOMElement();
  });
});

describe("Breadcrumbs", () => {
  it("links back up and marks the page itself", () => {
    render(<Breadcrumbs path="/projects/shop/pipeline/edit" />);
    expect(screen.getByRole("navigation", { name: "You are here" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Pipelines" })).toHaveAttribute("href", "/pipelines");
    expect(screen.getByRole("link", { name: "shop" })).toHaveAttribute("href", "/projects/shop/pipeline");
    expect(screen.getByText("Edit")).toHaveAttribute("aria-current", "page");
  });
  it("is not drawn on an area's own page", () => {
    const { container } = render(<Breadcrumbs path="/projects" />);
    expect(container).toBeEmptyDOMElement();
  });
});
