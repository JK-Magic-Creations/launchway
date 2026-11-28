import { act, cleanup, fireEvent, render, renderHook, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ListBody, ListHeader, ListRows, ListToolbar, Pager, focusList, paginate, pageNumbers, str, useListView } from "./index";
import { oneOf } from "../../urlState";

afterEach(() => { cleanup(); vi.useRealTimers(); });
beforeEach(() => history.replaceState(null, "", "/things"));

const FILTERS = { host: oneOf("git.example", "github.com") as ReturnType<typeof oneOf<string>>, any: str };
const CFG = { tabs: ["all", "mine"], sorts: ["recent", "name"], filters: FILTERS, pageSize: 10 };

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
  it("reads a filter value its codec refuses as all, and says which was refused", () => {
    history.replaceState(null, "", "/things?host=Klingon&any=whatever");
    const { result } = renderHook(() => useListView(CFG));
    expect(result.current.filters).toEqual({ host: "", any: "whatever" });
    expect(result.current.rejected).toEqual({ host: "Klingon" });
    expect(result.current.narrowed).toBe(true);
  });
  it("keeps two lists on one page apart with a prefix", () => {
    history.replaceState(null, "", "/things?b_tab=mine&tab=mine");
    const a = renderHook(() => useListView({ ...CFG, prefix: "a_" })).result;
    const b = renderHook(() => useListView({ ...CFG, prefix: "b_" })).result;
    expect(a.current.tab).toBe("all");
    expect(b.current.tab).toBe("mine");
    act(() => a.current.setQ("x"));
    expect(location.search).toContain("a_q=x");
    expect(location.search).not.toContain("b_q");
  });
  it("clears the tab, the search and the filters but keeps the sort", () => {
    history.replaceState(null, "", "/things?tab=mine&q=x&host=github.com&sort=name");
    const { result } = renderHook(() => useListView(CFG));
    act(() => result.current.clear());
    expect(location.search).toBe("?sort=name");
  });
  it("gives each tab a real address that keeps the rest of the view", () => {
    history.replaceState(null, "", "/things?q=x&page=2");
    const { result } = renderHook(() => useListView(CFG));
    expect(result.current.tabHref("mine")).toBe("/things?q=x&tab=mine");
    expect(result.current.tabHref("all")).toBe("/things?q=x");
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
  it("says what is shown, marks the current page, moves between pages and then focuses the list", () => {
    vi.useFakeTimers();
    const go = vi.fn();
    render(<><table id="lk-rows-repositories" tabIndex={-1}><tbody /></table><Pager noun="repositories" at={2} pages={3} from={26} to={50} total={61} onPage={go} /></>);
    expect(screen.getAllByText("Showing 26 to 50 of 61 repositories").length).toBe(2);
    expect(screen.getByRole("status")).toHaveTextContent("Showing 26 to 50 of 61 repositories");
    expect(screen.getByRole("button", { name: "Page 2" })).toHaveAttribute("aria-current", "page");
    fireEvent.click(screen.getByRole("button", { name: "Page 3" }));
    fireEvent.click(screen.getByRole("button", { name: "Previous page" }));
    act(() => { vi.runAllTimers(); });
    expect(go.mock.calls).toEqual([[3], [1]]);
    expect(document.getElementById("lk-rows-repositories")).toHaveFocus();
  });
  it("speaks a new count only after a pause", () => {
    vi.useFakeTimers();
    const { rerender } = render(<Pager noun="things" at={1} pages={1} from={1} to={3} total={3} onPage={() => {}} />);
    rerender(<Pager noun="things" at={1} pages={1} from={1} to={2} total={2} onPage={() => {}} />);
    expect(screen.getByRole("status")).toHaveTextContent("Showing 1 to 3 of 3 things");
    act(() => { vi.advanceTimersByTime(700); });
    expect(screen.getByRole("status")).toHaveTextContent("Showing 1 to 2 of 2 things");
  });
  it("draws no page numbers for one page", () => {
    render(<Pager noun="repositories" at={1} pages={1} from={1} to={3} total={3} onPage={() => {}} />);
    expect(screen.queryByRole("button")).toBeNull();
  });
  it("pages by cursor, with or without a total", () => {
    const prev = vi.fn(), next = vi.fn();
    render(<Pager noun="things" from={26} to={50} cursor={{ hasPrev: true, hasNext: false, onPrev: prev, onNext: next }} />);
    expect(screen.getAllByText("Showing 26 to 50 things").length).toBe(2);
    expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Previous" }));
    expect(prev).toHaveBeenCalled();
  });
});

function Bar(p: Partial<React.ComponentProps<typeof ListToolbar>>) {
  return <ListToolbar noun="things" tabs={[{ id: "all", label: "All", count: 4 }, { id: "mine", label: "Mine", count: 0 }]} tab="all" tabHref={(id) => `/things?tab=${id}`} onTab={() => {}} q="" onQ={() => {}}
    sorts={[{ id: "recent", label: "Last activity" }, { id: "name", label: "Name" }]} sort="recent" onSort={() => {}} {...p} />;
}

describe("the toolbar", () => {
  it("draws the views as links with the current one marked, and a count only above zero, named All, 4", () => {
    render(<Bar />);
    expect(screen.queryByRole("tablist")).toBeNull();
    const all = screen.getByRole("link", { name: /^All,\s?4$/ });
    expect(all).toHaveAttribute("aria-current", "true");
    expect(screen.getByRole("link", { name: "Mine" })).toHaveAttribute("href", "/things?tab=mine");
  });
  it("chooses a view on a plain click and leaves a modified click to the browser", () => {
    const pick = vi.fn();
    render(<Bar onTab={pick} />);
    fireEvent.click(screen.getByRole("link", { name: "Mine" }));
    fireEvent.click(screen.getByRole("link", { name: "Mine" }), { ctrlKey: true });
    expect(pick).toHaveBeenCalledTimes(1);
    expect(pick).toHaveBeenCalledWith("mine");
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
  it("hides the sort with one way to sort and the views with one view, and leaves room for an extra", () => {
    render(<Bar sorts={[{ id: "recent", label: "Last activity" }]} tabs={[{ id: "all", label: "All" }]} extra={<button type="button">Columns</button>} />);
    expect(screen.queryByLabelText("Sort")).toBeNull();
    expect(screen.queryByRole("navigation", { name: "Which things" })).toBeNull();
    expect(screen.getByRole("button", { name: "Columns" })).toBeTruthy();
  });
  it("does not take the / key (the do bar has it)", () => {
    render(<Bar />);
    fireEvent.keyDown(document.body, { key: "/" });
    expect(screen.getByLabelText("Filter things")).not.toHaveFocus();
    expect(screen.getByLabelText("Filter things")).not.toHaveAttribute("aria-keyshortcuts");
  });
  it("commits the search after a pause or on Enter, not at each key, and follows a change from outside", () => {
    vi.useFakeTimers();
    const q = vi.fn();
    const { rerender } = render(<Bar onQ={q} />);
    const box = screen.getByLabelText("Filter things");
    fireEvent.change(box, { target: { value: "a" } });
    fireEvent.change(box, { target: { value: "ap" } });
    expect(q).not.toHaveBeenCalled();
    act(() => { vi.advanceTimersByTime(300); });
    expect(q).toHaveBeenCalledTimes(1);
    expect(q).toHaveBeenCalledWith("ap");
    fireEvent.change(box, { target: { value: "api" } });
    fireEvent.keyDown(box, { key: "Enter" });
    expect(q).toHaveBeenLastCalledWith("api");
    rerender(<Bar onQ={q} q="api" />);
    rerender(<Bar onQ={q} q="" />);
    expect(box).toHaveValue("");
  });
});

describe("what the body shows", () => {
  const base = { noun: "things", loading: false, loaded: true, error: null, onRetry: () => {}, count: 0, narrowed: false, onClear: () => {}, empty: { title: "No things yet", body: "Make one." } };
  it("shows a loading line while the first read is out", () => {
    render(<ListBody {...base} loading loaded={false}><p>rows</p></ListBody>);
    expect(screen.getByRole("status")).toHaveTextContent("Loading things");
    expect(screen.queryByText("rows")).toBeNull();
  });
  it("shows only the error with a retry when nothing was ever loaded", () => {
    const retry = vi.fn();
    render(<ListBody {...base} loaded={false} error={new Error("down")} onRetry={retry}><p>rows</p></ListBody>);
    expect(screen.getByRole("alert")).toHaveTextContent("down");
    expect(screen.queryByText("No things yet")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(retry).toHaveBeenCalled();
  });
  it("shows the error and the empty state together when a later read fails with nothing to show", () => {
    render(<ListBody {...base} error={new Error("late")}><p>rows</p></ListBody>);
    expect(screen.getByRole("alert")).toHaveTextContent("late");
    expect(screen.getByText("No things yet")).toBeTruthy();
  });
  it("tells nothing-matches from nothing-here-yet, and puts focus back on the search after Clear", () => {
    vi.useFakeTimers();
    const clear = vi.fn();
    render(<><input id="lk-find-things" aria-label="Filter things" /><ListBody {...base} narrowed onClear={clear}><p>rows</p></ListBody></>);
    expect(screen.getByText("No things match")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Clear the filters" }));
    act(() => { vi.runAllTimers(); });
    expect(clear).toHaveBeenCalled();
    expect(screen.getByLabelText("Filter things")).toHaveFocus();
  });
  it("says nothing-here-yet with the next step", () => {
    render(<ListBody {...base}><p>rows</p></ListBody>);
    expect(screen.getByText("No things yet")).toBeTruthy();
    expect(screen.getByText("Make one.")).toBeTruthy();
  });
  it("keeps the rows and adds the error when a later read fails, and marks the rows busy while refreshing", () => {
    render(<ListBody {...base} count={2} refreshing error={new Error("late")}><p>rows</p></ListBody>);
    expect(screen.getByText("rows").parentElement).toHaveAttribute("aria-busy", "true");
    expect(screen.getByRole("alert")).toHaveTextContent("late");
  });
});

describe("the rows", () => {
  const items = [{ id: "1", name: "alpha", owner: "sam" }];
  it("is a table with explicit roles, columns by id, the tile as decoration inside the name cell, and no reserved room for what is not given", () => {
    render(<ListRows noun="things" label="Things" nameHeader="Thing" columns={[{ id: "owner", header: "Owner", render: (r) => r.owner }]} items={items} rowKey={(r) => r.id}
      name={(r) => <a href="/x">{r.name}</a>} lines={() => ["first", null, "third"]} tile={() => "T"} />);
    const t = screen.getByRole("table", { name: "Things" });
    expect(t.tagName).toBe("TABLE");
    expect(within(t).getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["Thing", "Owner"]);
    expect(within(t).getByText("sam")).toHaveAttribute("data-label", "Owner");
    expect(within(t).getByText("T")).toHaveAttribute("aria-hidden", "true");
    expect(within(t).getByRole("link", { name: "alpha" }).closest("td")).toContainElement(within(t).getByText("T"));
    expect(t.style.getPropertyValue("--lk-cols")).toBe("minmax(0, 2.4fr) minmax(0, 1.2fr)");
  });
  it("adds a star and a menu column when given", () => {
    render(<ListRows noun="things" label="Things" nameHeader="Thing" columns={[]} items={items} rowKey={(r) => r.id} name={(r) => r.name} star={() => <button type="button">s</button>} menu={() => <button type="button">m</button>} />);
    expect(screen.getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["Thing", "Star", "More"]);
  });
  it("moves focus to the list, or to the search when there is no list", () => {
    render(<><input id="lk-find-things" aria-label="Filter things" /></>);
    focusList("things");
    expect(screen.getByLabelText("Filter things")).toHaveFocus();
  });
});

describe("the header", () => {
  it("has one primary action and the others behind More actions, or no menu when there are none", () => {
    const { rerender } = render(<ListHeader title="Things" description="All of them." primary={<button type="button">New thing</button>} more={[{ id: "i", label: "Import", onChoose: () => {} }]} />);
    expect(screen.getByRole("heading", { name: "Things" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "New thing" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "More actions" }));
    expect(screen.getByRole("menuitem", { name: "Import" })).toBeTruthy();
    rerender(<ListHeader title="Things" primary={<button type="button">New thing</button>} more={[]} />);
    expect(screen.queryByRole("button", { name: "More actions" })).toBeNull();
  });
});
