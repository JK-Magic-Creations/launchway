import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { scan } from "../../test/axe";
import { WidgetEditor } from "./WidgetEditor";

let calls: { method: string; path: string; body?: Record<string, unknown> }[] = [];
const INFO = { widgets: [], views: ["list", "number", "chart", "table", "line-of-changes"], metrics: ["runs", "success_rate"], entities: { runs: { project: null, status: ["failed", "succeeded"] }, launches: { project: null } } };
beforeEach(() => {
  calls = [];
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const method = init?.method ?? "GET";
    calls.push({ method, path: String(input), body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    if (method === "POST") return json({ id: "x-abc123", ...calls[calls.length - 1].body }, 201);
    return json(INFO);
  }));
});
afterEach(() => vi.unstubAllGlobals());

describe("the widget editor", () => {
  it("makes a widget from a definition, and offers only what the server says a source may use", async () => {
    const saved = vi.fn();
    const { container } = render(<WidgetEditor projects={[{ name: "web" }] as never} canOrg={false} leads={[]} onSaved={saved} onClose={() => {}} />);
    await screen.findByRole("option", { name: "launches" });
    expect(screen.queryByRole("option", { name: "Everyone" })).toBeNull(); // not an administrator
    expect(screen.queryByRole("option", { name: "Everyone in a project" })).toBeNull(); // leads nothing
    await userEvent.type(screen.getByLabelText("Title"), "Failed on web");
    await userEvent.selectOptions(screen.getByLabelText("status"), "failed");
    await userEvent.type(screen.getByLabelText("project"), "web");
    expect(await scan(container)).toEqual([]);
    await userEvent.click(screen.getByRole("button", { name: "Make the widget" }));
    await waitFor(() => expect(saved).toHaveBeenCalled());
    const post = calls.find((c) => c.method === "POST")!;
    expect(post.path).toBe("/api/v1/dashboard/custom-widgets");
    expect(post.body).toMatchObject({ title: "Failed on web", view: "list", sizes: ["m"], audience: "person", source: { kind: "query", query: { entity: "runs", filters: { status: "failed", project: "web" }, limit: 10 } } });
  });
  it("names a lookup step for code, and says nothing runs in the browser", async () => {
    render(<WidgetEditor projects={[{ name: "web" }] as never} canOrg leads={["web"]} onSaved={() => {}} onClose={() => {}} />);
    await screen.findByRole("option", { name: "launches" });
    await userEvent.selectOptions(screen.getByLabelText("Source"), "code");
    expect(screen.getByText(/gets no secrets/)).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Everyone" })).toBeInTheDocument();
  });
});
