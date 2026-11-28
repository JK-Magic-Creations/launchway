import { act, cleanup, fireEvent, render, renderHook, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ListBody, ListRows, ListToolbar, MoreMenu, Pager, paginate, pageNumbers, useListView } from "./index";

afterEach(cleanup);
beforeEach(() => history.replaceState(null, "", "/things"));

const CFG = { tabs: ["all", "mine"], sorts: ["recent", "name"], filters: ["host"], pageSize: 10 };

describe("the list view in the address", () => {
  it("reads the defaults, writes choices and leaves defaults out", () => {
    const { result } = renderHook(() => useListView(CFG));
    expect(result.current).toMatchObject({ tab: "all", q: "", sort: "recent", page: 1, narrowed: false });
    act(() => result.current.setTab("mine"));
    act(() => result.current.setFilter("host", "git.example"));
    act(() => result.current.setSort("name"));
    expect(location.search).toBe("?tab=mine&host=git.example&sort=name");
    expect(result.current).toMatchObject({ tab: "mine", sort: "name", narrowed: true });
    act(() => result.current.setTab("all"));
    expect(location.search).toBe("?host=git.example&sort=name");
  });
  it("goes back to page 1 when what is shown changes, and survives a reload", () => {
    history.replaceState(null, "", "/things?page=3");
    const { result, unmount } = renderHook(() => useListView(CFG));
    expect(result.current.page).toBe(3);
    act(() => result.current.setQ("api"));
    expect(location.search).toBe("?q=api");
    unmount();
    expect(renderHook(() => useListView(CFG)).result.current.q).toBe("api");
  });
  it("falls back to the first tab and sort for an address nobody should have written", () => {
    history.replaceState(null, "", "/things?tab=nope&sort=nope&page=-4");
    const { result } = renderHook(() => useListView(CFG));
    expect(result.current).toMatchObject({ tab: "all", sort: "recent", page: 1 });
  });
  it("clears the tab, the search and the filters but keeps the sort", () => {
    history.replaceState(null, "", "/things?tab=mine&q=x&host=h&sort=name");
    const { result } = renderHook(() => useListView(CFG));
    act(() => result.current.clear());
    expect(location.search).toBe("?sort=name");
  });
});

describe("paging", () => {
  it("cuts a page, and clamps a page past the end", () => {
    const items = Array.from({ length: 46 }, (_, i) => i);
    expect(paginate(items, 1, 7)).toMatchObject({ from: 1, to: 7, total: 46, pages: 7, at: 1 });
    expect(paginate(items, 99, 7)).toMatchObject({ from: 43, to: 46, at: 7 });
    expect(paginate([], 1, 7)).toMatchObject({ from: 0, to: 0, total: 0, pages: 1, slice: [] });
  });
  it("draws a window of page numbers with gaps", () => {
    expect(pageNumbers(1, 5)).toEqual([1, 2, 3, 4, 5]);
    expect(pageNumbers(1, 20)).toEqual([1, 2, null, 20]);
    expect(pageNumbers(10, 20)).toEqual([1, null, 9, 10, 11, null, 20]);
    expect(pageNumbers(20, 20)).toEqual([1, null, 19, 20]);
  });
  it("says what is shown, marks the current page and moves between pages", () => {
    const go = vi.fn();
    render(<Pager noun="repositories" at={2} pages={3} from={26} to={50} total={61} onPage={go} />);
    expect(screen.getByRole("status")).toHaveTextContent("Showing 26 to 50 of 61 repositories");
    expect(screen.getByRole("button", { name: "Page 2" })).toHaveAttribute("aria-current", "page");
    fireEvent.click(screen.getByRole("button", { name: "Page 3" }));
    fireEvent.click(screen.getByRole("button", { name: "Previous page" }));
    expect(go.mock.calls).toEqual([[3], [1]]);
  });
  it("draws no page numbers for one page", () => {
    render(<Pager noun="repositories" at={1} pages={1} from={1} to={3} total={3} onPage={() => {}} />);
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByRole("status")).toHaveTextContent("Showing 1 to 3 of 3 repositories");
  });
});

function Bar(p: Partial<React.ComponentProps<typeof ListToolbar>>) {
  return <ListToolbar noun="things" tabs={[{ id: "all", label: "All", count: 4 }, { id: "mine", label: "Mine", count: 0 }]} tab="all" onTab={() => {}} q="" onQ={() => {}}
    sorts={[{ id: "recent", label: "Last activity" }, { id: "name", label: "Name" }]} sort="recent" onSort={() => {}} {...p} />;
}

describe("the toolbar", () => {
  it("shows a tab's count only above zero", () => {
    render(<Bar />);
    expect(screen.getByRole("tab", { name: /All/ })).toHaveTextContent("All4");
    expect(screen.getByRole("tab", { name: /Mine/ })).toHaveTextContent(/^Mine$/);
  });
  it("hides a filter with fewer than two options, unless it is set", () => {
    const f = (value: string, n: number) => [{ id: "host", label: "Host", allLabel: "Host: all", value, options: Array.from({ length: n }, (_, i) => ({ value: `h${i}`, label: `h${i}` })) }];
    const { rerender } = render(<Bar filters={f("", 1)} />);
    expect(screen.queryByLabelText("Host")).toBeNull();
    rerender(<Bar filters={f("", 2)} />);
    expect(screen.getByLabelText("Host")).toBeTruthy();
    rerender(<Bar filters={f("h0", 1)} />);
    expect(screen.getByLabelText("Host")).toBeTruthy();
  });
  it("hides the sort with one way to sort and the tabs with one tab", () => {
    render(<Bar sorts={[{ id: "recent", label: "Last activity" }]} tabs={[{ id: "all", label: "All" }]} />);
    expect(screen.queryByLabelText("Sort")).toBeNull();
    expect(screen.queryByRole("tablist")).toBeNull();
  });
  it("focuses the search on /, but not while typing somewhere else", () => {
    render(<><Bar /><textarea aria-label="Note" /></>);
    fireEvent.keyDown(document.body, { key: "/" });
    expect(screen.getByLabelText("Filter things")).toHaveFocus();
    const note = screen.getByLabelText("Note");
    note.focus();
    fireEvent.keyDown(note, { key: "/" });
    expect(note).toHaveFocus();
  });
});

describe("what the body shows", () => {
  const base = { noun: "things", loading: false, error: null, onRetry: () => {}, count: 0, narrowed: false, onClear: () => {}, empty: { title: "No things yet", body: "Make one." } };
  it("shows a skeleton while the first read is out", () => {
    render(<ListBody {...base} loading><p>rows</p></ListBody>);
    expect(screen.getByRole("status")).toHaveTextContent("Loading things");
    expect(screen.queryByText("rows")).toBeNull();
  });
  it("shows the error with a retry when nothing was ever loaded", () => {
    const retry = vi.fn();
    render(<ListBody {...base} error={new Error("down")} onRetry={retry}><p>rows</p></ListBody>);
    expect(screen.getByRole("alert")).toHaveTextContent("down");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(retry).toHaveBeenCalled();
  });
  it("tells nothing-matches from nothing-here-yet", () => {
    const clear = vi.fn();
    const { rerender } = render(<ListBody {...base} narrowed onClear={clear}><p>rows</p></ListBody>);
    expect(screen.getByText("No things match")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Clear the filters" }));
    expect(clear).toHaveBeenCalled();
    rerender(<ListBody {...base}><p>rows</p></ListBody>);
    expect(screen.getByText("No things yet")).toBeTruthy();
    expect(screen.getByText("Make one.")).toBeTruthy();
  });
  it("keeps the rows and adds the error when a later read fails", () => {
    render(<ListBody {...base} count={2} error={new Error("late")}><p>rows</p></ListBody>);
    expect(screen.getByText("rows")).toBeTruthy();
    expect(screen.getByRole("alert")).toHaveTextContent("late");
  });
});

describe("the rows", () => {
  it("is a table with named columns, the name as a link and cells that name themselves", () => {
    render(<ListRows label="Things" nameHeader="Thing" columns={[{ id: "a", header: "Owner" }]} rows={[{ key: "1", name: <a href="/x">alpha</a>, lines: ["first", null, "third"], cells: ["sam"], star: <button type="button">s</button>, menu: <button type="button">m</button> }]} />);
    const t = screen.getByRole("table", { name: "Things" });
    expect(within(t).getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["Type", "Thing", "Owner", "Follow", "More"]);
    expect(within(t).getByRole("link", { name: "alpha" })).toBeTruthy();
    expect(within(t).getByText("sam")).toHaveAttribute("data-label", "Owner");
  });
});

describe("the more menu", () => {
  it("draws nothing without entries", () => {
    const { container } = render(<MoreMenu label="More" entries={[]} />);
    expect(container.firstChild).toBeNull();
  });
  it("opens on the first entry, moves with the arrows and closes on Escape back to its button", () => {
    const a = vi.fn();
    render(<MoreMenu label="More for x" entries={[{ id: "a", label: "Do a", onChoose: a }, { id: "b", label: "Open b", href: "/b" }]} />);
    const btn = screen.getByRole("button", { name: "More for x" });
    fireEvent.click(btn);
    const items = screen.getAllByRole("menuitem");
    expect(items[0]).toHaveFocus();
    fireEvent.keyDown(items[0], { key: "ArrowDown" });
    expect(items[1]).toHaveFocus();
    expect(items[1]).toHaveAttribute("href", "/b");
    fireEvent.keyDown(items[1], { key: "Escape" });
    expect(screen.queryByRole("menu")).toBeNull();
    expect(btn).toHaveFocus();
    fireEvent.click(btn);
    fireEvent.click(screen.getByRole("menuitem", { name: "Do a" }));
    expect(a).toHaveBeenCalled();
  });
});
