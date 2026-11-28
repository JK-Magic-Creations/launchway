import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Catalog, DashboardLayout, WidgetDef } from "../api/dashboard";
import { scan } from "../test/axe";
import { me } from "../test/fixtures";
import { homeFixture } from "../test/mockApi";
import { Home } from "./Home";
import { mostRelevant } from "./home/widgets";

const def = (id: string, title: string, sizes: WidgetDef["sizes"], scopes: WidgetDef["scopes"] = []): WidgetDef =>
  ({ id, title, description: `About ${title}`, view: "list", sizes, scopes, source: "", settings: {} });
const CATALOG: Catalog = {
  max_widgets: 24, roles: [{ id: "approver", title: "Approver" }, { id: "developer", title: "Developer" }],
  widgets: [def("needs", "Needs you", ["m", "l"], ["mine", "team", "all"]), def("clearances", "{Clearances} waiting on me", ["s", "m"]), def("failed", "Failed {runs}", ["s", "m"], ["mine", "team", "all"]),
    def("activity", "Recent activity", ["m", "l"], ["mine", "team", "all"]), def("setup", "Finish setting up", ["s", "m"]),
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
    expect(titles()).toEqual(["Needs you", "Clearances waiting on me", "Failed Sorties"]);
    expect(screen.queryByText(/By category|Explore|Pick up where you left off/)).toBeNull();
    expect(screen.queryByRole("button", { name: /Add a (Flight|Squadron)/ })).toBeNull();
  });

  it("shows what needs the person, and the scope switch changes the list asked for", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    const needs = (await screen.findByRole("heading", { level: 2, name: /Needs you/ })).closest("section") as HTMLElement;
    expect(await within(needs).findByText(/Sortie #7 of shop-api failed on main/)).toBeInTheDocument();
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
    expect(titles()).toEqual(["Clearances waiting on me", "Needs you", "Failed Sorties"]);
    expect(document.activeElement).toBe(screen.getByRole("heading", { level: 2, name: /Needs you/ }).closest("section"));

    await user.click(screen.getByRole("button", { name: "Remove Failed Sorties" }));
    expect(titles()).toEqual(["Clearances waiting on me", "Needs you"]);

    await user.click(screen.getByRole("button", { name: /Add widget/ }));
    const dialog = screen.getByRole("dialog", { name: "Add a widget" });
    await user.click(within(dialog).getByRole("button", { name: "Add Recent activity" }));
    expect(titles()).toEqual(["Clearances waiting on me", "Needs you", "Recent activity"]);

    await waitFor(() => expect(saved().at(-1)?.body).toMatchObject({ widgets: [{ id: "clearances" }, { id: "needs", size: "l" }, { id: "activity" }] }));

    await user.click(screen.getByRole("button", { name: "Reset to my role's default" }));
    await waitFor(() => expect(titles()).toEqual(["Needs you", "Clearances waiting on me", "Failed Sorties"]));
    expect(calls.some((c) => c.method === "DELETE")).toBe(true);
  });

  it("writes the last change at once when Done is pressed, to the layout it was made on", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    await screen.findByRole("heading", { level: 2, name: /Needs you/ });
    await user.click(screen.getByRole("button", { name: /Customize/ }));
    await user.click(screen.getByRole("button", { name: "Remove Failed Sorties" }));
    await user.click(screen.getByRole("button", { name: "Done" }));
    expect(saved().at(-1)?.body).toMatchObject({ widgets: [{ id: "needs" }, { id: "clearances" }] });
    expect(saved().filter((c) => c.path.includes("/dashboards/roles"))).toHaveLength(0);
  });

  it("snoozes and sets aside an entry of Needs you, for the person alone", async () => {
    const user = userEvent.setup();
    render(<Home me={me({ admin: false })} />);
    const needs = (await screen.findByRole("heading", { level: 2, name: /Needs you/ })).closest("section") as HTMLElement;
    await user.click(await within(needs).findByRole("button", { name: "Snooze a day" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/attention/dismiss" && JSON.stringify(c.body) === JSON.stringify({ key: "failed:run_7", snooze_hours: 24 }))).toBe(true));
    await user.click(within(needs).getByRole("button", { name: "Set aside" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/attention/dismiss" && (c.body as { snooze_hours: number }).snooze_hours === 0)).toBe(true));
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
