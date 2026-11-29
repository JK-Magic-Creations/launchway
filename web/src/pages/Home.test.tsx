import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Catalog, DashboardLayout } from "../api/dashboard";
import { me } from "../test/fixtures";
import { homeFixture } from "../test/mockApi";
import { Home } from "./Home";
import { forget as forgetHome } from "../dash/api";
import { scan } from "../test/axe";
import { registry } from "../dash/registry";
import { defineWidget } from "../dash/contract";

// The page draws a widget from the registry alone: the server's list names the roles, the limit and the custom widgets.
const CATALOG: Catalog = { max_widgets: 24, roles: [{ id: "approver", title: "Approver" }, { id: "developer", title: "Developer" }], widgets: [] };
const DEFAULT: DashboardLayout = { widgets: [{ id: "needs", size: "m" }, { id: "clearances", size: "s" }, { id: "finished", size: "m" }] };

let mine: { layout: DashboardLayout; customized: boolean };
let calls: { method: string; path: string; body?: unknown }[] = [];
beforeEach(() => {
  forgetHome(); // the widgets share reads made a moment ago; each test asks afresh
  calls = [];
  mine = { layout: DEFAULT, customized: false };
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input), method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ method, path, body });
    const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
    if (path.startsWith("/api/v1/dashboard/widgets")) return json(CATALOG);
    if (path.startsWith("/api/v1/me/dashboard")) {
      // A body with no widgets only keeps the page's viewing or period; the arrangement stays as it was.
      if (method === "PUT") mine = body.widgets ? { layout: { ...body }, customized: true } : { layout: { ...mine.layout, ...body }, customized: mine.customized };
      if (method === "DELETE") mine = { layout: DEFAULT, customized: false };
      return json({ role: "developer", default: DEFAULT, ...mine });
    }
    if (path.startsWith("/api/v1/home")) return json(homeFixture());
    if (path.startsWith("/api/v1/units")) return json({ squadrons: [{ name: "shop", display_name: "Shop", flights: 2, needs: 1, failing: 1, running: 1 }], unfiled: [] });
    if (path.startsWith("/api/v1/launch-lines")) return json([]);
    if (path.startsWith("/api/v1/pulls/inbox")) return json({ items: [] });
    if (path.startsWith("/api/v1/approvals") || path.startsWith("/api/v1/projects") || path.startsWith("/api/v1/runs?") || path.startsWith("/api/v1/runners") || path.startsWith("/api/v1/environments")) return json([]);
    return json({});
  }));
});
afterEach(() => { vi.unstubAllGlobals(); forgetHome(); });

const titles = () => screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent?.replace(/\d+$/, "").trim());
const saved = () => calls.filter((c) => c.method === "PUT" && c.path.startsWith("/api/v1/me/dashboard"));

describe("Home as a grid of widgets", () => {
  it("draws the widgets of the person's layout, in order, with no Guide column and no old sections", async () => {
    render(<Home me={me({ admin: false })} />);
    expect(await screen.findByRole("heading", { level: 2, name: /Needs you/ })).toBeInTheDocument();
    expect(titles()).toEqual(["Needs you", "Clearances waiting", "Finished Flights"]);
    expect(screen.queryByText(/By category|Explore|Pick up where you left off/)).toBeNull();
    expect(screen.queryByRole("button", { name: /Add a (Flight|Squadron)/ })).toBeNull();
  });

  it("has one page-level choice of whose things Home shows, which every widget follows and which is kept for the person", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    const needs = (await screen.findByRole("heading", { level: 2, name: /Needs you/ })).closest("section") as HTMLElement;
    expect(await within(needs).findByText(/#7 of shop-api failed on main/)).toBeInTheDocument();
    // No card has a choice of its own any more; the page has one, in the title row, and it starts at My Projects.
    expect(screen.queryByRole("combobox", { name: /What .* shows/ })).toBeNull();
    const group = screen.getByRole("group", { name: "Whose things Home shows" });
    expect(within(group).getAllByRole("button").map((b) => [b.textContent, b.getAttribute("aria-pressed")])).toEqual([["Mine", "false"], ["My Projects", "true"], ["Everything I can see", "false"]]);
    expect(calls.some((c) => c.path.startsWith("/api/v1/home?view=team"))).toBe(true);
    await user.click(within(group).getByRole("button", { name: "Everything I can see" }));
    await waitFor(() => expect(calls.some((c) => c.path.startsWith("/api/v1/home?view=all"))).toBe(true));
    await waitFor(() => expect(calls.some((c) => c.path.startsWith("/api/v1/approvals?view=all"))).toBe(true)); // the Clearances card follows it too
    await waitFor(() => expect(saved().at(-1)?.body).toEqual({ viewing: "all" })); // only the choice: the arrangement is not touched
    expect(within(group).getByRole("button", { name: "Everything I can see" })).toHaveAttribute("aria-pressed", "true");
  });

  it("has no accessibility violations with the page's choice, the period and the notice for a person in no Project", async () => {
    mine = { layout: { widgets: [{ id: "needs", size: "m" }, { id: "metrics", size: "l" }], viewing: "mine", period: 30 }, customized: true };
    const { container } = render(<Home me={me({ admin: false })} />);
    await screen.findByRole("group", { name: "Whose things Home shows" });
    await screen.findByText(/#7 of shop-api failed on main/);
    expect(await scan(container)).toEqual([]);
  });

  it("keeps the period for the page, and draws its control only when a widget uses it", async () => {
    const user = userEvent.setup();
    expect(DEFAULT.widgets.some((w) => w.id === "metrics")).toBe(false);
    const { unmount } = render(<Home me={me({ admin: false })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    expect(screen.queryByRole("combobox", { name: "Period" })).toBeNull();
    unmount();
    mine = { layout: { widgets: [{ id: "needs", size: "m" }, { id: "metrics", size: "l" }], viewing: "mine", period: 7 }, customized: true };
    render(<Home me={me({ admin: false })} />);
    const period = await screen.findByRole("combobox", { name: "Period" });
    expect(period).toHaveValue("7");
    expect(screen.getByRole("button", { name: "Mine" })).toHaveAttribute("aria-pressed", "true");
    expect(await screen.findByText("Your Projects")).toBeInTheDocument(); // the delivery measures are the team's: the header says so under Mine
    await user.selectOptions(period, "90");
    await waitFor(() => expect(saved().at(-1)?.body).toEqual({ period: 90 }));
  });

  it("tells a person in no Project so, and offers Everything I can see", async () => {
    const user = userEvent.setup();
    const fixture = homeFixture();
    fixture.counts.projects = 0;
    const base = globalThis.fetch;
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      if (path.startsWith("/api/v1/home?view=team")) return new Response(JSON.stringify(fixture), { status: 200, headers: { "Content-Type": "application/json" } });
      return base(input, init);
    }));
    render(<Home me={me({ admin: false })} />);
    expect(await screen.findByText(/You are not in a Project yet/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Show everything I can see" }));
    await waitFor(() => expect(screen.queryByText(/You are not in a Project yet/)).toBeNull());
    expect(screen.getByRole("button", { name: "Everything I can see" })).toHaveAttribute("aria-pressed", "true");
  });

  it("customizes: resize, move with the keyboard, remove, add from the catalog, and reset", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    await user.click(screen.getByRole("button", { name: /Customize/ }));
    expect(screen.getByRole("region", { name: "Customize Home" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Full width: Needs you" }));
    expect(screen.getByRole("heading", { level: 2, name: /Needs you/ }).closest("section")).toHaveClass("l");

    const card = screen.getByRole("heading", { level: 2, name: /Needs you/ }).closest("section") as HTMLElement;
    card.focus();
    await user.keyboard("{ArrowRight}");
    expect(titles()).toEqual(["Clearances waiting", "Needs you", "Finished Flights"]);
    expect(document.activeElement).toBe(screen.getByRole("heading", { level: 2, name: /Needs you/ }).closest("section"));

    await user.click(screen.getByRole("button", { name: "Remove Finished Flights" }));
    expect(titles()).toEqual(["Clearances waiting", "Needs you"]);

    await user.click(screen.getByRole("button", { name: /Add widget/ }));
    const dialog = screen.getByRole("dialog", { name: "Add a widget" });
    await user.click(within(dialog).getByRole("button", { name: "Add Finished Flights" }));
    expect(titles()).toEqual(["Clearances waiting", "Needs you", "Finished Flights"]);

    await waitFor(() => expect(saved().at(-1)?.body).toMatchObject({ widgets: [{ id: "clearances" }, { id: "needs", size: "l" }, { id: "finished" }] }));

    await user.click(screen.getByRole("button", { name: "Reset to my role's default" }));
    await waitFor(() => expect(titles()).toEqual(["Needs you", "Clearances waiting", "Finished Flights"]));
    expect(calls.some((c) => c.method === "DELETE")).toBe(true);
  });

  it("writes the last change at once when Done is pressed, to the layout it was made on", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    await user.click(screen.getByRole("button", { name: /Customize/ }));
    await user.click(screen.getByRole("button", { name: "Remove Finished Flights" }));
    await user.click(screen.getByRole("button", { name: "Done" }));
    expect(saved().at(-1)?.body).toMatchObject({ widgets: [{ id: "needs" }, { id: "clearances" }] });
    expect(saved().filter((c) => c.path.includes("/dashboards/roles"))).toHaveLength(0);
  });

  it("snoozes and sets aside an entry of Needs you, for the person alone", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    const needs = (await screen.findByRole("heading", { level: 2, name: /Needs you/ })).closest("section") as HTMLElement;
    await user.click(await within(needs).findByRole("button", { name: /^More for / }));
    await user.click(within(needs).getByRole("menuitem", { name: "Snooze a day" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/attention/dismiss" && JSON.stringify(c.body) === JSON.stringify({ key: "failed:run_7", snooze_hours: 24 }))).toBe(true));
    await user.click(within(needs).getByRole("button", { name: /^More for / }));
    await user.click(within(needs).getByRole("menuitem", { name: "Set aside" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/attention/dismiss" && (c.body as { snooze_hours: number }).snooze_hours === 0)).toBe(true));
  });

  it("says in the header what the Needs you card counts, in the right number", async () => {
    forgetHome();
    render(<Home me={me({ admin: false })} />);
    const needs = (await screen.findByRole("heading", { level: 2, name: /Needs you/ })).closest("section") as HTMLElement;
    expect(await within(needs).findByText("1")).toBeInTheDocument();
    expect(await screen.findByText("1 thing needs you")).toBeInTheDocument();
    expect(screen.queryByText(/waits for your decision|wait for your decision/)).toBeNull();
  });

  it("lists a failed entry with one main button and the other actions in a menu the keyboard can use, and leaves Clearances to their own widget", async () => {
    const user = userEvent.setup();
    forgetHome();
    const answer = homeFixture();
    answer.needs = [{ key: "decision:run_2/approve", kind: "decision", tone: "warn", project: "shop-web", title: "Waiting for a decision: Release shop-web to production", why: "Paused.", do: "Review", since: 1000, href: "/runs/run_2?step=approve" }, ...answer.needs];
    const plain = vi.mocked(fetch).getMockImplementation()!;
    vi.mocked(fetch).mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => (String(input).startsWith("/api/v1/home") ? new Response(JSON.stringify(answer), { status: 200, headers: { "Content-Type": "application/json" } }) : plain(input, init)));
    render(<Home me={me({ admin: false })} />);
    const needs = (await screen.findByRole("heading", { level: 2, name: /Needs you/ })).closest("section") as HTMLElement;
    const row = (await within(needs).findByText(/#7 of shop-api failed on main/)).closest("li") as HTMLElement;
    expect(within(needs).queryByText(/Release shop-web/)).toBeNull();
    // One main button, and a menu button for the rest; no Snooze or Set aside button of its own.
    expect(within(row).getAllByRole("link").filter((a) => a.classList.contains("btn-primary"))).toHaveLength(1);
    expect(within(row).queryByRole("button", { name: "Snooze a day" })).toBeNull();
    const more = within(row).getByRole("button", { name: /^More for / });
    expect(more).toHaveAttribute("aria-haspopup", "menu");
    more.focus();
    await user.keyboard("{Enter}");
    expect(within(row).getByRole("menuitem", { name: "Snooze a day" })).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(within(row).getByRole("menuitem", { name: "Set aside" })).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(within(row).queryByRole("menu")).toBeNull();
    expect(more).toHaveFocus();
    // The sentence counts what the card counts, and the Clearance that waits on the person apart; it says nothing of changes on their way.
    expect(await screen.findByText("1 thing needs you")).toBeInTheDocument();
    expect(screen.queryByText(/on their way|on its way/)).toBeNull();
  });

  it("keeps the header and the focus right when an entry is set aside", async () => {
    const user = userEvent.setup();
    forgetHome();
    const answer = homeFixture();
    answer.needs = [{ key: "failed:run_2", kind: "failed", tone: "bad", project: "shop-web", title: "Flight #118 of shop-web failed", why: "Broken.", do: "See", since: 1000, href: "/runs/run_2" }, ...answer.needs];
    const plain = vi.mocked(fetch).getMockImplementation()!;
    vi.mocked(fetch).mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input), json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
      if (path.startsWith("/api/v1/attention/dismiss")) { const key = JSON.parse(String(init?.body)).key; answer.needs = answer.needs.filter((n) => n.key !== key); return json({}); }
      return path.startsWith("/api/v1/home") ? json(answer) : plain(input, init);
    });
    render(<Home me={me({ admin: false })} />);
    expect(await screen.findByText("2 things need you")).toBeInTheDocument();
    const needs = screen.getByRole("heading", { level: 2, name: /Needs you/ }).closest("section") as HTMLElement;
    await user.click(within(needs).getAllByRole("button", { name: /^More for / })[0]);
    await user.click(within(needs).getByRole("menuitem", { name: "Set aside" }));
    // The header is read from the same answer as the card, so it follows at once, and focus lands on the next row's menu button.
    expect(await screen.findByText("1 thing needs you")).toBeInTheDocument();
    await waitFor(() => expect(within(needs).getByRole("button", { name: /^More for Flight #7/ })).toHaveFocus());
    await user.click(within(needs).getByRole("button", { name: /^More for / }));
    await user.click(within(needs).getByRole("menuitem", { name: "Set aside" }));
    await waitFor(() => expect(within(needs).queryByRole("button", { name: /^More for / })).toBeNull());
    await waitFor(() => expect(screen.getByRole("heading", { level: 2, name: /Needs you/ })).toHaveFocus());
    await waitFor(() => expect(screen.getAllByText("Nothing needs you.")).toHaveLength(2)); // the card and the sentence under the title
  });

  it("says each status in the words of the rest of the UI, and each count in the right number", async () => {
    forgetHome();
    mine = { layout: { widgets: [{ id: "finished", size: "m" }, { id: "projects", size: "m" }] }, customized: true };
    render(<Home me={me({ admin: true, runners: true })} />);
    const finishedCard = (await screen.findByRole("heading", { level: 2, name: /Finished Flights/ })).closest("section") as HTMLElement;
    expect(await within(finishedCard).findByText(/^succeeded on main/)).toBeInTheDocument();
    expect(within(finishedCard).queryByText(/passed on/)).toBeNull();
    const projects = screen.getByRole("heading", { level: 2, name: /My Projects/ }).closest("section") as HTMLElement;
    expect(await within(projects).findByText(/1 needs a look/)).toBeInTheDocument();
    expect(within(projects).queryByText(/1 need a look/)).toBeNull();
  });

  it("adds a note, edits its text and keeps it with its settings", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    await user.click(screen.getByRole("button", { name: /Customize/ }));
    await user.click(screen.getByRole("button", { name: /Add widget/ }));
    await user.click(within(screen.getByRole("dialog", { name: "Add a widget" })).getByRole("button", { name: "Add Note" }));
    const edit = screen.getByRole("dialog", { name: "Edit Note" });
    await user.type(within(edit).getByLabelText("Text"), "Runbook: **call Ana**");
    await user.click(within(edit).getByRole("button", { name: "Save" }));
    expect(await screen.findByText("call Ana")).toBeInTheDocument();
    await waitFor(() => expect(saved().at(-1)?.body).toMatchObject({ widgets: [{ id: "needs" }, { id: "clearances" }, { id: "finished" }, { id: "note", settings: { text: "Runbook: **call Ana**" } }] }));
  });

  it("lets an administrator arrange the default of a role the same way", async () => {
    const user = userEvent.setup();
    vi.mocked(fetch).mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input), method = init?.method ?? "GET";
      calls.push({ method, path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
      if (path.startsWith("/api/v1/dashboard/widgets")) return json(CATALOG);
      if (path.startsWith("/api/v1/dashboards/roles/")) return json({ role: "approver", layout: { widgets: [{ id: "clearances", size: "s" }] }, customized: false, built_in: DEFAULT });
      if (path.startsWith("/api/v1/me/dashboard")) return json({ role: "administrator", default: DEFAULT, ...mine });
      if (path.startsWith("/api/v1/launch-lines")) return json([]);
      return json(path.startsWith("/api/v1/home") ? homeFixture() : {});
    });
    render(<Home me={me({ admin: true })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    await user.click(screen.getByRole("button", { name: /Customize/ }));
    await user.selectOptions(screen.getByLabelText("Arranging"), "approver");
    await waitFor(() => expect(titles()).toEqual(["Clearances waiting"]));
    await user.click(screen.getByRole("button", { name: "Move Clearances waiting later" }));
    await user.click(screen.getByRole("button", { name: "Wide: Clearances waiting" }));
    await waitFor(() => expect(calls.some((c) => c.method === "PUT" && c.path === "/api/v1/dashboards/roles/approver")).toBe(true));
  });

  it("has no accessibility violations, drawing or arranging", async () => {
    const user = userEvent.setup();
    const { container } = render(<main><Home me={me({ admin: false })} /></main>);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    expect(await scan(container)).toEqual([]);
    await user.click(screen.getByRole("button", { name: /Customize/ }));
    expect(await scan(container)).toEqual([]);
  });
});

describe("a widget that is only in the registry", () => {
  it("is drawn by the page with its title, rows and main action, with nothing else touched: a new widget is one file", async () => {
    const sample = defineWidget<string[]>({
      id: "sample", title: "{Runs} to sample", question: "Which Flights should be looked at?", sizes: ["m"], levels: ["home"],
      load: async () => ["one", "two"],
      show: { kind: "list", rows: (names) => names.map((n) => ({ key: n, title: `Flight ${n}`, primary: { label: "Look", href: `/runs/${n}` } })) },
      empty: "None.",
    });
    registry.set("sample", sample);
    try {
      mine = { layout: { widgets: [{ id: "sample", size: "m" }, { id: "needs", size: "m" }] }, customized: true };
      render(<Home me={me({ admin: false })} />);
      const card = (await screen.findByRole("heading", { level: 2, name: /Flights to sample/ })).closest("section") as HTMLElement;
      expect(await within(card).findByText("Flight one")).toBeInTheDocument();
      expect(within(card).getByRole("link", { name: "Look: Flight two" })).toHaveAttribute("href", "/runs/two");
      // It is in the catalog panel too, found by its question.
      await userEvent.click(screen.getByRole("button", { name: /Customize/ }));
      await userEvent.click(screen.getByRole("button", { name: "Remove Flights to sample" }));
      await userEvent.click(screen.getByRole("button", { name: /Add widget/ }));
      expect(within(screen.getByRole("dialog", { name: "Add a widget" })).getByText("Which Flights should be looked at?")).toBeInTheDocument();
    } finally { registry.delete("sample"); }
  });

  it("says a widget it does not know is not in this version while arranging, so it can be removed, and skips it otherwise", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    mine = { layout: { widgets: [{ id: "needs", size: "m" }, { id: "ghost", size: "s" }] }, customized: true };
    render(<Home me={me({ admin: false })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    expect(screen.queryByText(/not in this version/)).toBeNull();
    expect(warn).toHaveBeenCalledWith(expect.stringContaining("ghost"));
    await userEvent.click(screen.getByRole("button", { name: /Customize/ }));
    expect(screen.getByText("This widget is not in this version.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Remove ghost" }));
    expect(screen.queryByText(/not in this version/)).toBeNull();
    warn.mockRestore();
  });

  it("leaves out a widget the person may not have (Finish setting up, Queue and Runners), and while arranging says it is not available so it can be removed", async () => {
    mine = { layout: { widgets: [{ id: "needs", size: "m" }, { id: "setup", size: "s" }, { id: "queue", size: "s" }] }, customized: true };
    render(<Home me={me({ admin: false, runners: false })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    expect(titles()).toEqual(["Needs you"]);
    await userEvent.click(screen.getByRole("button", { name: /Customize/ }));
    expect(screen.getAllByText("Not available to you.")).toHaveLength(2);
    await userEvent.click(screen.getByRole("button", { name: "Remove Finish setting up" }));
    expect(screen.getAllByText("Not available to you.")).toHaveLength(1);
  });
});
