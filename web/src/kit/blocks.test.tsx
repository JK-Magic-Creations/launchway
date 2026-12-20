import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Bar } from "./Bar.tsx";
import { Breadcrumb } from "./Breadcrumb.tsx";
import { Card } from "./Card.tsx";
import { Facts } from "./Facts.tsx";
import { FilterTabs } from "./FilterTabs.tsx";
import { Graph } from "./Graph.tsx";
import { layoutGraph, nodeHeight, nodeWidth } from "./graphLayout.ts";
import { PageHeader } from "./PageHeader.tsx";
import { Palette } from "./Palette.tsx";
import { RowList } from "./RowList.tsx";
import { StatTile } from "./StatTile.tsx";
import { Tabs } from "./Tabs.tsx";

describe("Card", () => {
  it("is a region named by its heading, with the link to the whole and the columns it takes", () => {
    render(
      <Card title="Needs attention" go={{ label: "See all", to: "/all" }} span={8}>
        <p>Inside</p>
      </Card>,
    );
    const region = screen.getByRole("region", { name: "Needs attention" });
    expect(region.className).toBe("card span-8 supporting");
    expect(within(region).getByRole("link", { name: "See all" }).getAttribute("href")).toBe("/all");
  });

  it("has no link when it has nowhere to go", () => {
    render(<Card title="Plain">x</Card>);
    expect(screen.queryByRole("link")).toBeNull();
  });
});

describe("StatTile", () => {
  it("shows a number, its name and a line, and is one link when it has an address", () => {
    render(
      <StatTile label="Repositories" value="58" unit="of 60" to="/repositories" span={3}>
        3 changed today
      </StatTile>,
    );
    const link = screen.getByRole("link");
    expect(link.getAttribute("href")).toBe("/repositories");
    expect(link.textContent).toContain("Repositories");
    expect(link.textContent).toContain("58 of 60");
    expect(link.textContent).toContain("3 changed today");
  });

  it("is not a link without an address", () => {
    render(<StatTile label="Stations" value="2" />);
    expect(screen.queryByRole("link")).toBeNull();
  });
});

describe("RowList", () => {
  it("draws a line for each row, as a link when it has an address, with the words of its result", () => {
    render(
      <RowList
        label="Runs"
        rows={[
          { id: "a", title: "one", detail: "main", code: true, lead: <span>Passed</span>, end: "now", to: "/run/a" },
          { id: "b", title: "two", icon: { name: "cross", tone: "bad" } },
        ]}
      />,
    );
    const list = screen.getByRole("list", { name: "Runs" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(within(list).getByRole("link", { name: /one/ }).getAttribute("href")).toBe("/run/a");
    expect(within(list).queryByRole("link", { name: /two/ })).toBeNull();
  });
});

describe("Tabs and FilterTabs", () => {
  it("marks the current tab as the current page", () => {
    render(
      <Tabs
        label="Sections"
        current="b"
        tabs={[
          { id: "a", label: "Alpha", to: "/x" },
          { id: "b", label: "Beta", to: "/x?tab=b", count: 3 },
        ]}
      />,
    );
    expect(screen.getByRole("link", { name: /Beta/ }).getAttribute("aria-current")).toBe("page");
    expect(screen.getByRole("link", { name: "Alpha" }).getAttribute("aria-current")).toBeNull();
  });

  it("presses one filter at a time and tells the page", () => {
    const choose = vi.fn();
    render(
      <FilterTabs
        label="Which"
        value="all"
        onChange={choose}
        options={[
          { id: "all", label: "All", count: 5 },
          { id: "mine", label: "Mine" },
        ]}
      />,
    );
    expect(screen.getByRole("button", { name: /All/ }).getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(screen.getByRole("button", { name: "Mine" }));
    expect(choose).toHaveBeenCalledWith("mine");
  });
});

describe("Bar, Facts, Breadcrumb and the header's badge", () => {
  it("shows a bar with a name, facts in pairs and a trail", () => {
    render(
      <>
        <Bar label="3 of 8 done" value={3} max={8} />
        <Facts items={[{ name: "Owner", value: "Riley" }]} />
        <Breadcrumb trail={[{ label: "Projects", to: "/projects" }]} here="Checkout" />
        <PageHeader title="Checkout" badge={<span>Sample data</span>} mark={<span>B</span>} />
      </>,
    );
    expect(screen.getByLabelText("3 of 8 done").getAttribute("max")).toBe("8");
    expect(screen.getByText("Owner").tagName).toBe("DT");
    expect(screen.getByRole("navigation", { name: "Breadcrumb" }).textContent).toContain("Checkout");
    expect(screen.getByText("Sample data")).toBeTruthy();
  });
});

describe("layoutGraph", () => {
  const nodes = [
    { id: "a", title: "A", subtitle: "a" },
    { id: "b", title: "B", subtitle: "b" },
    { id: "c", title: "C", subtitle: "c" },
    { id: "d", title: "D", subtitle: "d" },
  ];

  it("puts each thing one column right of what it depends on, from the data alone", () => {
    const layout = layoutGraph(nodes, [
      { from: "a", to: "b", label: "x" },
      { from: "c", to: "b", label: "x" },
      { from: "b", to: "d", label: "y" },
    ]);
    const at = (id: string) => layout.nodes.find((n) => n.id === id);
    expect(at("a")?.x).toBe(at("c")?.x);
    expect((at("b")?.x ?? 0) - (at("a")?.x ?? 0)).toBeGreaterThan(nodeWidth);
    expect((at("d")?.x ?? 0) > (at("b")?.x ?? 0)).toBe(true);
    expect(at("a")?.y).not.toBe(at("c")?.y);
    expect(layout.edges).toHaveLength(3);
    expect(layout.height).toBeGreaterThanOrEqual(2 * nodeHeight);
  });

  it("draws a cycle and leaves out a link to something that is not there", () => {
    const layout = layoutGraph(nodes.slice(0, 2), [
      { from: "a", to: "b", label: "x" },
      { from: "b", to: "a", label: "y" },
      { from: "a", to: "zzz", label: "z" },
    ]);
    expect(layout.nodes).toHaveLength(2);
    expect(layout.edges).toHaveLength(2);
  });

  it("joins two things in one column with a straight line", () => {
    const layout = layoutGraph(nodes.slice(0, 2), [
      { from: "a", to: "b", label: "x" },
      { from: "b", to: "a", label: "y" },
    ]);
    expect(layout.edges.length).toBeGreaterThan(0);
    const same = layoutGraph(nodes.slice(0, 3), [
      { from: "a", to: "b", label: "x" },
      { from: "a", to: "c", label: "y" },
      { from: "b", to: "c", label: "z" },
    ]);
    expect(same.edges.some((e) => e.path.includes("V"))).toBe(false);
  });
});

describe("layoutGraph, a link from a thing to itself", () => {
  it("draws it as a straight line in its own column", () => {
    const layout = layoutGraph([{ id: "a", title: "A", subtitle: "a" }], [{ from: "a", to: "a", label: "loop" }]);
    expect(layout.edges).toHaveLength(1);
    expect(layout.edges[0]?.path).toContain("V");
    const two = layoutGraph(
      [
        { id: "a", title: "A", subtitle: "a" },
        { id: "b", title: "B", subtitle: "b" },
      ],
      [
        { from: "a", to: "b", label: "x" },
        { from: "b", to: "b", label: "self" },
      ],
    );
    expect(two.edges).toHaveLength(2);
    expect(layoutGraph([], []).nodes).toHaveLength(0);
  });
});

describe("Graph", () => {
  it("is a picture with a name, and writes its links as a list", () => {
    render(
      <Graph
        label="Software graph of Checkout"
        nodes={[
          { id: "r", title: "checkout", subtitle: "repository", mark: "finding" },
          { id: "p", title: "build", subtitle: "pipeline" },
        ]}
        edges={[{ from: "r", to: "p", label: "builds", dashed: true }]}
      />,
    );
    expect(screen.getByRole("img", { name: "Software graph of Checkout" })).toBeTruthy();
    expect(screen.getByText("checkout builds build")).toBeTruthy();
  });
});

describe("Palette", () => {
  const items = [
    { id: "1", group: "Pages", label: "Home", to: "/" },
    { id: "2", group: "Projects", label: "Checkout", detail: "Cart app", to: "/projects/checkout" },
    { id: "3", group: "Projects", label: "Catalog", to: "/projects/catalog" },
  ];

  it("filters by every word, moves with the arrow keys and goes where Enter says", () => {
    const close = vi.fn();
    render(<Palette items={items} onClose={close} />);
    const box = screen.getByRole("combobox");
    expect(screen.getAllByRole("option")).toHaveLength(3);
    fireEvent.change(box, { target: { value: "cart che" } });
    expect(screen.getAllByRole("option")).toHaveLength(1);
    fireEvent.change(box, { target: { value: "" } });
    fireEvent.keyDown(box, { key: "ArrowDown" });
    expect(box.getAttribute("aria-activedescendant")).toBe(screen.getAllByRole("option")[1]?.id);
    fireEvent.keyDown(box, { key: "Enter" });
    expect(close).toHaveBeenCalled();
    expect(window.location.pathname).toBe("/projects/checkout");
  });

  it("says when nothing matches, and closes on Escape", () => {
    const close = vi.fn();
    render(<Palette items={items} onClose={close} note="Reading the projects…" />);
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "zzz" } });
    expect(screen.getByText(/Nothing matches/)).toBeTruthy();
    expect(screen.getByText("Reading the projects…")).toBeTruthy();
    fireEvent(screen.getByRole("dialog", { hidden: true }), new Event("cancel", { cancelable: true }));
    expect(close).toHaveBeenCalled();
  });
});
