import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { scan } from "../test/axe";
import { defineWidget, type Action, type RowView } from "./contract";
import { forget, once, whenForgotten } from "./api";
import { Shell } from "./Shell";
import { ctxFor } from "./test";
import { Toasts } from "./toast";

const rowOf = (n: number, over: Partial<RowView> = {}): RowView => ({ key: "k" + n, title: "Row " + n, detail: "detail " + n, ...over });
const many = (n: number) => Array.from({ length: n }, (_, i) => rowOf(i + 1));

/** A widget whose data is a list of rows, and what `load` does is set by the test. */
function widget(load: () => Promise<RowView[]>, over: Record<string, unknown> = {}) {
  return defineWidget<RowView[]>({ id: "thing", title: "Things", question: "?", sizes: ["m"], levels: ["home"], load, show: { kind: "list", rows: (d) => d }, empty: "Nothing here.", ...over });
}
const draw = (def: ReturnType<typeof widget>, size: "s" | "m" | "l" = "m", settings = {}) =>
  render(<><section aria-labelledby="w-thing"><Shell def={def} id="thing" size={size} ctx={ctxFor()} settings={settings} /></section><Toasts /></>);

afterEach(() => { forget(); vi.useRealTimers(); });

describe("the shell: states", () => {
  it("shows a skeleton while loading, with the card marked busy, then the rows", async () => {
    let done!: (r: RowView[]) => void;
    const { container } = draw(widget(() => new Promise((r) => { done = r; })));
    expect(container.querySelector(".wskel")).not.toBeNull();
    expect(container.querySelector(".wb")).toHaveAttribute("aria-busy", "true");
    await act(async () => done(many(2)));
    expect(await screen.findByText("Row 2")).toBeInTheDocument();
    expect(container.querySelector(".wskel")).toBeNull();
    expect(container.querySelector(".wb")).toHaveAttribute("aria-busy", "false");
  });

  it("says its empty text, and counts zero", async () => {
    draw(widget(async () => []));
    expect(await screen.findByText("Nothing here.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: /Things/ })).toHaveTextContent("Things 0");
  });

  it("says it could not be loaded, with the reason, and Try again reads again", async () => {
    const user = userEvent.setup();
    const load = vi.fn<() => Promise<RowView[]>>().mockRejectedValueOnce(new Error("the server is away")).mockResolvedValue(many(1));
    draw(widget(load));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/This could not be loaded\.\s*The server is away/);
    expect(screen.queryByText("Nothing here.")).toBeNull(); // a failure never looks like an empty list
    await user.click(within(alert).getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Row 1")).toBeInTheDocument();
    expect(load).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("keeps what it had, and says so, when a later read fails", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const load = vi.fn<() => Promise<RowView[]>>().mockResolvedValueOnce(many(1)).mockRejectedValue(new Error("down"));
    draw(widget(load, { live: ["run"], every: 1000 }));
    expect(await screen.findByText("Row 1")).toBeInTheDocument();
    // The live channel is not to be had in a test, so the fallback poll runs.
    await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Not up to date"));
    expect(screen.getByText("Row 1")).toBeInTheDocument();
  });

  it("reads again when its context changes, and does not show the answer for the old one", async () => {
    const load = vi.fn(async (c: { viewing: string }) => [rowOf(1, { title: "for " + c.viewing })]);
    const def = widget(load as never);
    const { rerender } = render(<Shell def={def} id="thing" size="m" ctx={ctxFor({ viewing: "mine" })} />);
    expect(await screen.findByText("for mine")).toBeInTheDocument();
    rerender(<Shell def={def} id="thing" size="m" ctx={ctxFor({ viewing: "all" })} />);
    expect(screen.queryByText("for mine")).toBeNull();
    expect(await screen.findByText("for all")).toBeInTheDocument();
  });

  it("draws the count the widget gives, a link to View all, and the title with the vocabulary applied", async () => {
    draw(widget(async () => many(2), { title: "{Runs} in the air", count: () => 7, viewAll: () => "/runs" }));
    const h = await screen.findByRole("heading", { level: 2, name: /in the air/ });
    expect(h).toHaveTextContent(/Flights in the air 7/);
    expect(await screen.findByRole("link", { name: "View all: Flights in the air" })).toHaveAttribute("href", "/runs");
  });

  it("has no accessibility violations: loaded, empty and failed", async () => {
    for (const load of [async () => many(2).map((r, i) => ({ ...r, status: "ok" as const, primary: { label: "Open", href: "/x" + i }, more: [{ label: "Other", href: "/y" }] })), async () => [], () => Promise.reject(new Error("no"))]) {
      const { container, unmount } = render(<main><section aria-labelledby="w-thing"><Shell def={widget(load)} id="thing" size="m" ctx={ctxFor()} /></section></main>);
      await waitFor(() => expect(container.querySelector(".wskel")).toBeNull());
      expect(await scan(container)).toEqual([]);
      unmount();
    }
  });
});

describe("the shell: rows", () => {
  it("shows three rows of a small card, five of a wide one, eight of a full width one, with Show N more up to twenty", async () => {
    const user = userEvent.setup();
    for (const [size, shown] of [["s", 3], ["m", 5], ["l", 8]] as const) {
      const { container, unmount } = draw(widget(async () => many(25)), size);
      await screen.findByText("Row 1");
      expect(container.querySelectorAll("li.wrow")).toHaveLength(shown);
      await user.click(screen.getByRole("button", { name: `Show ${20 - shown} more` }));
      expect(container.querySelectorAll("li.wrow")).toHaveLength(20); // past twenty: View all
      await user.click(screen.getByRole("button", { name: "Show fewer" }));
      expect(container.querySelectorAll("li.wrow")).toHaveLength(shown);
      unmount();
    }
  });

  it("offers no Show more when everything fits", async () => {
    draw(widget(async () => many(5)));
    await screen.findByText("Row 5");
    expect(screen.queryByRole("button", { name: /Show \d+ more/ })).toBeNull();
  });

  it("draws status, a linked title, detail with the time, and progress", async () => {
    draw(widget(async () => [{ key: "a", title: "shop #1", href: "/runs/a", status: "run", detail: "step test", time: { at: 40_000, word: "for" }, progress: 40 }, { key: "b", title: "shop #2", status: "bad", time: { at: 40_000, word: "ago" } }]));
    expect(await screen.findByRole("link", { name: "shop #1" })).toHaveAttribute("href", "/runs/a");
    expect(screen.getByText("step test · 1m 0s")).toBeInTheDocument();
    expect(screen.getByRole("progressbar", { name: "shop #1 progress" })).toHaveAttribute("aria-valuenow", "40");
    expect(screen.getByRole("img", { name: "Failed" })).toBeInTheDocument();
    expect(screen.getByText("1m ago")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "shop #2" })).toBeNull(); // no href: not a link
  });

  it("shows the list as its count when the person chose that and the widget allows it", async () => {
    const def = widget(async () => many(3), { controls: { asNumber: (n: number) => (n === 1 ? "thing" : "things") } });
    const { unmount } = draw(def, "m", { view: "number" });
    expect(await screen.findByText("things")).toBeInTheDocument();
    expect(document.querySelector(".wbig")).toHaveTextContent("3");
    expect(screen.queryByText("Row 1")).toBeNull();
    unmount();
    draw(widget(async () => many(3)), "m", { view: "number" }); // a widget that does not allow it draws its rows
    expect(await screen.findByText("Row 1")).toBeInTheDocument();
  });

  it("offers set-aside rows behind a button, and says how many", async () => {
    const user = userEvent.setup();
    const def = defineWidget<RowView[]>({ id: "thing", title: "Things", question: "?", sizes: ["m"], levels: ["home"], load: async () => [], empty: "Nothing here.", show: { kind: "list", rows: (d) => d, aside: () => [rowOf(9)] } });
    draw(def);
    expect(await screen.findByText("Nothing here.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Show set aside (1)" }));
    expect(screen.getByText("Row 9")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Hide set aside (1)" }));
    expect(screen.queryByText("Row 9")).toBeNull();
  });
});

describe("the shell: actions", () => {
  const act1 = (over: Partial<Action> = {}): Action => ({ label: "Do it", run: vi.fn(async () => "Done it."), ...over });

  it("draws one visible button and puts the rest in a more menu the keyboard can use", async () => {
    const user = userEvent.setup();
    const run = vi.fn(async () => "Snoozed.");
    draw(widget(async () => [rowOf(1, { primary: { label: "Open", href: "/open" }, more: [{ label: "Snooze", run }, { label: "Set aside", run }] })]));
    const row = (await screen.findByText("Row 1")).closest("li") as HTMLElement;
    expect(within(row).getAllByRole("link").filter((a) => a.classList.contains("btn-primary"))).toHaveLength(1);
    expect(within(row).queryByRole("button", { name: "Snooze" })).toBeNull();
    const more = within(row).getByRole("button", { name: "More for Row 1" });
    more.focus();
    await user.keyboard("{Enter}");
    expect(within(row).getByRole("menuitem", { name: "Snooze" })).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(within(row).getByRole("menuitem", { name: "Set aside" })).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(within(row).queryByRole("menu")).toBeNull();
    expect(more).toHaveFocus();
  });

  it("runs an action, announces and shows its sentence, and reads the data again", async () => {
    const user = userEvent.setup();
    const a = act1();
    const load = vi.fn(async () => [rowOf(1, { primary: a })]);
    draw(widget(load));
    await user.click(await screen.findByRole("button", { name: "Do it: Row 1" }));
    expect(a.run).toHaveBeenCalledTimes(1);
    expect(await screen.findByText("Done it.")).toBeInTheDocument();
    await waitFor(() => expect(load).toHaveBeenCalledTimes(2));
  });

  it("tells the others who show the same data, when an action forgets it", async () => {
    const user = userEvent.setup();
    const told = vi.fn();
    const off = whenForgotten(told);
    draw(widget(async () => [rowOf(1, { primary: act1() })]));
    await user.click(await screen.findByRole("button", { name: "Do it: Row 1" }));
    await waitFor(() => expect(told).toHaveBeenCalled());
    off();
  });

  it("says when an action could not be done, and keeps the row", async () => {
    const user = userEvent.setup();
    draw(widget(async () => [rowOf(1, { primary: act1({ run: async () => { throw new Error("not allowed"); } }) })]));
    await user.click(await screen.findByRole("button", { name: "Do it: Row 1" }));
    expect(await screen.findAllByText("That could not be done. Not allowed")).toHaveLength(2); // in the message and on the row
    expect(screen.getByText("Row 1")).toBeInTheDocument();
  });

  it("asks before a dangerous action, and does nothing until it is confirmed", async () => {
    const user = userEvent.setup();
    const a = act1({ label: "Cancel", confirm: { title: "Cancel row 1?", body: "It cannot be undone.", go: "Cancel it", danger: true } });
    draw(widget(async () => [rowOf(1, { more: [a] })]));
    await user.click(await screen.findByRole("button", { name: "More for Row 1" }));
    await user.click(screen.getByRole("menuitem", { name: "Cancel" }));
    const dialog = screen.getByRole("dialog", { name: "Cancel row 1?" });
    expect(within(dialog).getByText("It cannot be undone.")).toBeInTheDocument();
    expect(a.run).not.toHaveBeenCalled();
    await user.click(within(dialog).getByRole("button", { name: "Not now" }));
    expect(a.run).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "More for Row 1" }));
    await user.click(screen.getByRole("menuitem", { name: "Cancel" }));
    expect(within(screen.getByRole("dialog")).getByRole("button", { name: "Cancel it" })).toHaveClass("btn-danger");
    await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Cancel it" }));
    await waitFor(() => expect(a.run).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("opens a flow of its own for an action that has one, and takes its result", async () => {
    const user = userEvent.setup();
    const Flow = ({ arg, close, done }: { arg: unknown; close(): void; done(s: string): void }) => (
      <div role="dialog" aria-label="Flow"><p>{String(arg)}</p><button type="button" onClick={() => { done("Flow finished."); close(); }}>Finish</button></div>
    );
    draw(widget(async () => [rowOf(1, { primary: { label: "Plan", dialog: Flow as never, arg: "with this" } })]));
    await user.click(await screen.findByRole("button", { name: "Plan: Row 1" }));
    expect(screen.getByText("with this")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Finish" }));
    expect(await screen.findByText("Flow finished.")).toBeInTheDocument();
  });

  it("switches an action off with its reason, in the button and for the screen reader", async () => {
    draw(widget(async () => [rowOf(1, { primary: act1({ allowed: () => "You need the operator role here." }), more: [act1({ label: "Other", allowed: () => "Not now." })] })]));
    const button = await screen.findByRole("button", { name: "Do it: Row 1" });
    expect(button).toBeDisabled();
    expect(button).toHaveAccessibleDescription("You need the operator role here.");
    expect(button).toHaveAttribute("title", "You need the operator role here.");
    await userEvent.click(screen.getByRole("button", { name: "More for Row 1" }));
    expect(screen.getByRole("menuitem", { name: "Other (Not now.)" })).toBeDisabled();
  });

  it("puts focus on the button that took the removed row's place, or on the heading when none is left", async () => {
    const user = userEvent.setup();
    let rows = [1, 2, 3];
    const drop = (n: number): Action => ({ removes: true, label: "Drop", run: async () => { rows = rows.filter((x) => x !== n); return "Dropped."; } });
    draw(widget(async () => rows.map((n) => rowOf(n, { more: [drop(n)] }))));
    await screen.findByText("Row 1");
    await user.click(screen.getByRole("button", { name: "More for Row 1" }));
    await user.click(screen.getByRole("menuitem", { name: "Drop" }));
    await waitFor(() => expect(screen.queryByText("Row 1")).toBeNull());
    await waitFor(() => expect(screen.getByRole("button", { name: "More for Row 2" })).toHaveFocus());
    await user.click(screen.getByRole("button", { name: "More for Row 3" }));
    await user.click(screen.getByRole("menuitem", { name: "Drop" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "More for Row 2" })).toHaveFocus()); // the last row takes it
    await user.click(screen.getByRole("button", { name: "More for Row 2" }));
    await user.click(screen.getByRole("menuitem", { name: "Drop" }));
    await waitFor(() => expect(screen.getByRole("heading", { level: 2, name: /Things/ })).toHaveFocus());
  });
});

describe("what the shell says about a failure", () => {
  it("says the server could not be reached for a network failure, and capitalises the server's reason", async () => {
    draw(widget(() => Promise.reject(new TypeError("Failed to fetch"))));
    expect(await screen.findByRole("alert")).toHaveTextContent("The server could not be reached.");
    expect(screen.queryByText(/Failed to fetch/)).toBeNull();
  });
});

describe("focus after an action", () => {
  it("is moved only by an action that removes the row: a re-run or cancel leaves it where it is", async () => {
    const user = userEvent.setup();
    let rows = [1, 2];
    const keep: Action = { label: "Keep", run: async () => { rows = [2]; return "Done."; } };
    draw(widget(async () => rows.map((n) => rowOf(n, { more: [keep] }))));
    await user.click(await screen.findByRole("button", { name: "More for Row 1" }));
    await user.click(screen.getByRole("menuitem", { name: "Keep" }));
    await waitFor(() => expect(screen.queryByText("Row 1")).toBeNull());
    expect(screen.getByRole("button", { name: "More for Row 2" })).not.toHaveFocus();
  });
});

describe("shared reads", () => {
  it("does not hand a read repeated for a change (a notice, a poll) a call older than the burst it belongs to", async () => {
    vi.useFakeTimers();
    let n = 0;
    const ask = vi.fn(async () => ++n);
    expect(await once("k", ask)).toBe(1);
    vi.advanceTimersByTime(100);
    expect(await once("k", ask, 500)).toBe(1); // the same burst of readers
    vi.advanceTimersByTime(1000);
    expect(await once("k", ask, 500)).toBe(2); // a call from before the change is not reused
    expect(await once("k", ask)).toBe(2); // first reads still share for three seconds
  });

  it("gives two askers within three seconds one call, and a failed call is not kept", async () => {
    const ask = vi.fn(async () => 1);
    await Promise.all([once("k", ask), once("k", ask)]);
    expect(ask).toHaveBeenCalledTimes(1);
    forget();
    await once("k", ask);
    expect(ask).toHaveBeenCalledTimes(2);
    const bad = vi.fn().mockRejectedValueOnce(new Error("x")).mockResolvedValue(2);
    await once("bad", bad).catch(() => undefined);
    expect(await once("bad", bad)).toBe(2);
  });
});
