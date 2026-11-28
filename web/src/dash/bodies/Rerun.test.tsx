import { render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import Rerun from "./Rerun";

afterEach(() => vi.unstubAllGlobals());
const draw = () => render(<Rerun arg={{ id: "r1", project: "web", number: 7 }} close={() => undefined} done={() => undefined} />);

describe("the re-run confirmation", () => {
  it("cannot be pressed until the server's plan has arrived", async () => {
    let plan!: (r: Response) => void;
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>((r) => { plan = r; })));
    draw();
    expect(screen.getByRole("button", { name: "Re-run" })).toBeDisabled();
    plan(new Response(JSON.stringify({ run: ["test"], reuse: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Re-run" })).toBeEnabled());
  });
  it("stays off when the server says it cannot run", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ error: "no" }), { status: 409, headers: { "Content-Type": "application/json" } })));
    draw();
    expect(await screen.findByText(/cannot be re-run now/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Re-run" })).toBeDisabled();
  });
});
