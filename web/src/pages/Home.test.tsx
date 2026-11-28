import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Catalog, DashboardLayout, WidgetDef } from "../api/dashboard";
import { scan } from "../test/axe";
import { me } from "../test/fixtures";
import { homeFixture } from "../test/mockApi";
import { Home } from "./Home";
import { forgetHome } from "./home/data";
import { mostRelevant } from "./home/widgets";

const def = (id: string, title: string, sizes: WidgetDef["sizes"], scopes: WidgetDef["scopes"] = []): WidgetDef =>
  ({ id, title, description: `About ${title}`, view: "list", sizes, scopes, source: "", settings: {} });
const CATALOG: Catalog = {
  max_widgets: 24, roles: [{ id: "approver", title: "Approver" }, { id: "developer", title: "Developer" }],
  widgets: [def("needs", "Needs you", ["m", "l"], ["mine", "team", "all"]), def("clearances", "{Clearances} waiting on me", ["s", "m"]), def("failed", "Failed {runs}", ["s", "m"], ["mine", "team", "all"]),
    def("activity", "Recent activity", ["m", "l"], ["mine", "team", "all"]), def("projects", "My {units}", ["m", "l"], ["mine", "team", "all"]), def("setup", "Finish setting up", ["s", "m"]),
    { ...def("note", "Note", ["s", "m", "l"]), view: "text", multiple: true, settings: { type: "object", properties: { title: { type: "string", title: "Title", format: "line", maxLength: 80 }, text: { type: "string", title: "Text", format: "textarea", maxLength: 4000 } } } }],
};
const DEFAULT: DashboardLayout = { widgets: [{ id: "needs", size: "m", scope: "mine" }, { id: "clearances", size: "s" }, { id: "failed", size: "s", scope: "mine" }] };

let mine: { layout: DashboardLayout; customized: boolean };
let calls: { method: string; path: string; body?: unknown }[] = [];
beforeEach(() => {
  calls = [];
  mine = { layout: DEFAULT, customized: false };
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input), method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ method, path, body });
    const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
    if (path.startsWith("/api/v1/dashboard/widgets")) return json(CATALOG);
    if (path.startsWith("/api/v1/me/dashboard")) {
      if (method === "PUT") mine = { layout: body, customized: true };
      if (method === "DELETE") mine = { layout: DEFAULT, customized: false };
      return json({ role: "developer", default: DEFAULT, ...mine });
    }
    if (path.startsWith("/api/v1/home")) return json(homeFixture());
    if (path.startsWith("/api/v1/launch-lines")) return json([]);
    if (path.startsWith("/api/v1/pulls/inbox")) return json({ items: [] });
    return json({});
  }));
});
afterEach(() => vi.unstubAllGlobals());

const titles = () => screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent?.replace(/\d+$/, "").trim());
const saved = () => calls.filter((c) => c.method === "PUT" && c.path.startsWith("/api/v1/me/dashboard"));

describe("Home as a grid of widgets", () => {
  it("draws the widgets of the person's layout, in order, with no Guide column and no old sections", async () => {
    render(<Home me={me({ admin: false })} />);
    expect(await screen.findByRole("heading", { level: 2, name: /Needs you/ })).toBeInTheDocument();
    expect(titles()).toEqual(["Needs you", "Clearances waiting on me", "Failed Flights"]);
    expect(screen.queryByText(/By category|Explore|Pick up where you left off/)).toBeNull();
    expect(screen.queryByRole("button", { name: /Add a (Flight|Squadron)/ })).toBeNull();
  });

  it("shows what needs the person, and the scope switch changes the list asked for", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    const needs = (await screen.findByRole("heading", { level: 2, name: /Needs you/ })).closest("section") as HTMLElement;
    expect(await within(needs).findByText(/#7 of shop-api failed on main/)).toBeInTheDocument();
    await user.selectOptions(within(needs).getByRole("combobox", { name: /What Needs you shows/ }), "all");
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/home?view=all")).toBe(true));
    await waitFor(() => expect(saved().at(-1)?.body).toMatchObject({ widgets: [{ id: "needs", scope: "all" }, { id: "clearances" }, { id: "failed" }] }));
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
    expect(titles()).toEqual(["Clearances waiting on me", "Needs you", "Failed Flights"]);
    expect(document.activeElement).toBe(screen.getByRole("heading", { level: 2, name: /Needs you/ }).closest("section"));

    await user.click(screen.getByRole("button", { name: "Remove Failed Flights" }));
    expect(titles()).toEqual(["Clearances waiting on me", "Needs you"]);

    await user.click(screen.getByRole("button", { name: /Add widget/ }));
    const dialog = screen.getByRole("dialog", { name: "Add a widget" });
    await user.click(within(dialog).getByRole("button", { name: "Add Recent activity" }));
    expect(titles()).toEqual(["Clearances waiting on me", "Needs you", "Recent activity"]);

    await waitFor(() => expect(saved().at(-1)?.body).toMatchObject({ widgets: [{ id: "clearances" }, { id: "needs", size: "l" }, { id: "activity" }] }));

    await user.click(screen.getByRole("button", { name: "Reset to my role's default" }));
    await waitFor(() => expect(titles()).toEqual(["Needs you", "Clearances waiting on me", "Failed Flights"]));
    expect(calls.some((c) => c.method === "DELETE")).toBe(true);
  });

  it("writes the last change at once when Done is pressed, to the layout it was made on", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    await user.click(screen.getByRole("button", { name: /Customize/ }));
    await user.click(screen.getByRole("button", { name: "Remove Failed Flights" }));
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

  it("gives a Clearance its own name, one main button, and the other actions in a menu the keyboard can use", async () => {
    const user = userEvent.setup();
    forgetHome();
    const answer = homeFixture();
    answer.needs = [{ key: "decision:run_2/approve", kind: "decision", tone: "warn", project: "shop-web", title: "Waiting for a decision: Release shop-web to production and tell the whole team about it afterwards", why: "Flight #1 of shop-web is paused until someone approves or rejects it.", do: "Review", since: 1000, href: "/runs/run_2?step=approve" }, ...answer.needs];
    const plain = vi.mocked(fetch).getMockImplementation()!;
    vi.mocked(fetch).mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => (String(input).startsWith("/api/v1/home") ? new Response(JSON.stringify(answer), { status: 200, headers: { "Content-Type": "application/json" } }) : plain(input, init)));
    render(<Home me={me({ admin: false })} />);
    const needs = (await screen.findByRole("heading", { level: 2, name: /Needs you/ })).closest("section") as HTMLElement;
    const title = await within(needs).findByText("Release shop-web to production and tell the whole team about it afterwards");
    expect(within(needs).queryByText(/Waiting for a decision/)).toBeNull();
    const row = title.closest("li") as HTMLElement;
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
    expect(await screen.findByText("2 things need you")).toBeInTheDocument();
  });

  it("keeps the header and the focus right when an entry is set aside", async () => {
    const user = userEvent.setup();
    forgetHome();
    const answer = homeFixture();
    answer.needs = [{ key: "decision:run_2/approve", kind: "decision", tone: "warn", project: "shop-web", title: "Release shop-web", why: "Paused.", do: "Review", since: 1000, href: "/runs/run_2" }, ...answer.needs];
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
    expect(await screen.findByText("Nothing needs you, and nothing is on its way.")).toBeInTheDocument();
  });

  it("says each status in the words of the rest of the UI, and each count in the right number", async () => {
    forgetHome();
    mine = { layout: { widgets: [{ id: "activity", size: "m", scope: "all" }, { id: "projects", size: "m", scope: "all" }] }, customized: true };
    render(<Home me={me({ admin: true, runners: true })} />);
    const activity = (await screen.findByRole("heading", { level: 2, name: /Recent activity/ })).closest("section") as HTMLElement;
    expect(await within(activity).findByText("succeeded on main")).toBeInTheDocument();
    expect(within(activity).queryByText(/passed on/)).toBeNull();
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
    await waitFor(() => expect(saved().at(-1)?.body).toMatchObject({ widgets: [{ id: "needs" }, { id: "clearances" }, { id: "failed" }, { id: "note", settings: { text: "Runbook: **call Ana**" } }] }));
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
    await waitFor(() => expect(titles()).toEqual(["Clearances waiting on me"]));
    await user.click(screen.getByRole("button", { name: "Move Clearances waiting on me later" }));
    await user.click(screen.getByRole("button", { name: "Wide: Clearances waiting on me" }));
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

describe("the three most relevant changes", () => {
  const l = (run: string, tone: string, done: number) => ({ run, tone, stations: Array.from({ length: 5 }, (_, i) => ({ state: i < done ? "done" : "idle" })) });
  it("puts what waits on the person first, then what failed, then the furthest along", () => {
    const lines = [l("a", "ok", 5), l("b", "bad", 2), l("c", "wait", 3), l("d", "run", 4), l("e", "run", 1)];
    expect(mostRelevant(lines, new Set(["c"])).map((x) => x.run)).toEqual(["c", "b", "a"]);
  });
});
