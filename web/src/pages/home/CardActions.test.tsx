import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { me } from "../../test/fixtures";
import { CancelFlight, RerunFailed } from "./CardActions";
import { Toasts } from "../../dash/toast";

let calls: { method: string; path: string; body?: unknown }[] = [];
beforeEach(() => {
  calls = [];
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input), method = init?.method ?? "GET";
    calls.push({ method, path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
    if (path.includes("/rerun") && method === "GET") return json({ from: ["test"], run: ["test", "ship"], reuse: ["build"] });
    if (path.includes("/rerun")) return json({ id: "r2", number: 8, project: "web" });
    return json({ ok: true });
  }));
});
afterEach(() => vi.unstubAllGlobals());

const operator = () => me({ roles: { web: "operator" }, admin: false });
const viewer = () => me({ roles: { web: "viewer" }, admin: false });

describe("one-click actions on cards", () => {
  it("show only to a person with the right, the server being the judge in the end", () => {
    const { container } = render(<><CancelFlight id="r1" project="web" number={7} me={viewer()} /><RerunFailed id="r1" project="web" number={7} me={viewer()} /></>);
    expect(container).toBeEmptyDOMElement();
  });

  it("cancel asks first, and calls the same endpoint as the Flight page", async () => {
    render(<><CancelFlight id="r1" project="web" number={7} me={operator()} /><Toasts /></>);
    await userEvent.click(screen.getByRole("button", { name: "Cancel web #7" }));
    expect(calls.some((c) => c.path.endsWith("/cancel"))).toBe(false); // nothing happens before the confirmation
    await userEvent.click(screen.getByRole("button", { name: "Cancel the Flight" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/runs/r1/cancel")).toBe(true));
    expect(await screen.findByText(/Cancel asked for web #7/)).toBeInTheDocument();
  });

  it("re-run shows the server's plan, starts the new Flight and offers an undo that cancels it", async () => {
    render(<><RerunFailed id="r1" project="web" number={7} me={operator()} /><Toasts /></>);
    await userEvent.click(screen.getByRole("button", { name: /Re-run the failed steps of web #7/ }));
    expect(await screen.findByText(/reuses 1 finished step/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Re-run" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/runs/r1/rerun")).toBe(true));
    await userEvent.click(await screen.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/runs/r2/cancel")).toBe(true));
  });
});
