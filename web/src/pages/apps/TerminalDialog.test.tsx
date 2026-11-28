import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AccessView } from "../../accessApi";
import type { LNode } from "../../launchApi";

// The emulator itself is a lazy chunk of its own; the test stands in a small terminal that records what it is given and what is typed.
const term = vi.hoisted(() => ({ written: [] as string[], onData: null as null | ((s: string) => void), onResize: null as null | ((c: number, r: number) => void), readOnly: false }));
vi.mock("./XTerm", () => ({
  default: ({ readOnly, onData, onResize, onReady }: { readOnly: boolean; onData: (s: string) => void; onResize: (c: number, r: number) => void; onReady: (h: { write: (d: Uint8Array | string) => void; focus: () => void }) => void }) => {
    term.onData = onData; term.onResize = onResize; term.readOnly = readOnly;
    queueMicrotask(() => onReady({ write: (d) => term.written.push(typeof d === "string" ? d : new TextDecoder().decode(d)), focus: () => undefined }));
    return <div data-testid="xterm" />;
  },
}));
vi.mock("../../accessApi", async (orig) => ({ ...(await orig<typeof import("../../accessApi")>()), accessApi: { open: vi.fn(), close: vi.fn().mockResolvedValue(undefined), input: vi.fn().mockResolvedValue(undefined), streamUrl: vi.fn(() => "/stream/s1") } }));

import { accessApi, b64 } from "../../accessApi";
import TerminalDialog from "./TerminalDialog";

class FakeSource {
  static last: FakeSource;
  handlers = new Map<string, (e: MessageEvent) => void>();
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  constructor(public url: string) { FakeSource.last = this; queueMicrotask(() => this.onopen?.()); }
  addEventListener(t: string, f: (e: MessageEvent) => void) { this.handlers.set(t, f); }
  close() { this.closed = true; }
  emit(t: string, data: unknown) { this.handlers.get(t)?.({ data: JSON.stringify(data) } as MessageEvent); }
}

const pod: LNode = { id: "Pod/shop/shop-aaa-1", kind: "Pod", name: "shop-aaa-1", namespace: "shop", health: "Healthy", containers: [{ name: "app", image: "i", ready: true, restarts: 0, state: "running" }, { name: "sidecar", image: "i", ready: true, restarts: 0, state: "running" }] };
const access = (o: Partial<AccessView> = {}): AccessView => ({ view: true, forward: false, shell: true, debug: false, production: false, reason_needed: false, record: true, idle_seconds: 600, max_seconds: 3600, ...o });

beforeEach(() => { term.written = []; vi.stubGlobal("EventSource", FakeSource); vi.mocked(accessApi.open).mockResolvedValue({ id: "s1", kind: "exec", expires_at: Date.now() + 3_600_000, read_only: false, recorded: true }); });
afterEach(() => { vi.unstubAllGlobals(); vi.clearAllMocks(); });

const open = (a: AccessView, env = "dev") => render(<TerminalDialog run="run_1" dep="dep_1" pod={pod} access={a} environment={env} onClose={() => undefined} />);

describe("the terminal in a pod", () => {
  it("says what is kept and for how long before it opens, and asks for no reason where none is needed", async () => {
    open(access());
    expect(screen.getByText(/This session is recorded/)).toBeInTheDocument();
    expect(screen.getByText(/ends after 10 minutes without typing, or after 1 hour/)).toBeInTheDocument();
    expect(screen.queryByLabelText("Why do you need it?")).toBeNull();
    expect(screen.getByLabelText("Container")).toBeInTheDocument();
  });
  it("needs a reason on production, and opens the session with it", async () => {
    const user = userEvent.setup();
    open(access({ production: true, reason_needed: true }), "prod");
    expect(screen.getByText(/a production environment/)).toBeInTheDocument();
    await user.type(screen.getByLabelText("Why do you need it?"), "incident 4821");
    await user.click(screen.getByRole("button", { name: "Open the terminal" }));
    await waitFor(() => expect(accessApi.open).toHaveBeenCalledWith("run_1", "dep_1", expect.objectContaining({ kind: "exec", pod: "shop-aaa-1", container: "app", tty: true, reason: "incident 4821" })));
  });
  it("shows what the pod prints, sends what is typed in order and the terminal's size, and ends the session when closed", async () => {
    const user = userEvent.setup();
    const { unmount } = open(access());
    await user.click(screen.getByRole("button", { name: "Open the terminal" }));
    await screen.findByTestId("xterm");
    await waitFor(() => expect(FakeSource.last).toBeDefined());
    expect(FakeSource.last.url).toBe("/stream/s1");
    await act(async () => { FakeSource.last.emit("frame", { o: b64("# hello\r\n") }); });
    await waitFor(() => expect(term.written.join("")).toContain("# hello"));
    await act(async () => { term.onData?.("ls\r"); term.onResize?.(100, 30); });
    await waitFor(() => expect(accessApi.input).toHaveBeenCalledTimes(2));
    expect(vi.mocked(accessApi.input).mock.calls[0][1]).toEqual({ i: b64("ls\r") });
    expect(vi.mocked(accessApi.input).mock.calls[1][1]).toEqual({ r: [100, 30] });
    expect(screen.getByText("Connected")).toBeInTheDocument();
    expect(screen.getByText("Recorded")).toBeInTheDocument();
    await act(async () => { FakeSource.last.emit("end", { state: "done", error: "" }); });
    expect(await screen.findByText("Ended")).toBeInTheDocument();
    unmount();
    await waitFor(() => expect(accessApi.close).toHaveBeenCalledWith("s1"));
  });
  it("shows a watch-only terminal as such and sends nothing typed", async () => {
    const user = userEvent.setup();
    vi.mocked(accessApi.open).mockResolvedValue({ id: "s1", kind: "exec", expires_at: Date.now() + 60_000, read_only: true, recorded: false });
    open(access({ shell_read_only: true }));
    expect(screen.getByText(/lets you watch only/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Open to watch" }));
    expect(await screen.findByText(/Watch only: nothing you type is sent/)).toBeInTheDocument();
    expect(term.readOnly).toBe(true);
    await act(async () => { term.onData?.("rm -rf /\r"); });
    expect(vi.mocked(accessApi.input).mock.calls.filter((c) => (c[1] as { i?: string }).i)).toHaveLength(0);
    expect(within(screen.getByRole("dialog")).queryByText("Recorded")).toBeNull();
  });
  it("says why when the server refuses, and stays on the form", async () => {
    const user = userEvent.setup();
    vi.mocked(accessApi.open).mockRejectedValue(new Error("access.shell is off for you on environment dev"));
    open(access());
    await user.click(screen.getByRole("button", { name: "Open the terminal" }));
    expect(await screen.findByText(/access.shell is off for you/)).toBeInTheDocument();
    expect(screen.queryByTestId("xterm")).toBeNull();
  });
});

describe("what a program in the pod can make the terminal do", () => {
  it("never follows a link it writes (OSC 8)", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: () => undefined, removeEventListener: () => undefined, addListener: () => undefined, removeListener: () => undefined }));
    window.matchMedia = window.matchMedia ?? (globalThis as never as { matchMedia: typeof window.matchMedia }).matchMedia;
    const real = await vi.importActual<{ default: React.ComponentType<{ readOnly: boolean; label: string; onData: () => void; onResize: () => void; onReady: (h: { write: (d: string) => void }) => void }> }>("./XTerm");
    const opened = vi.spyOn(window, "open").mockReturnValue(null);
    let h: { write: (d: string) => void } | null = null;
    const X = real.default;
    render(<X readOnly={false} label="t" onData={() => undefined} onResize={() => undefined} onReady={(x) => { h = x; }} />);
    h!.write("\x1b]8;;https://evil.example/\x1b\\click\x1b]8;;\x1b\\\r\n");
    await new Promise((r) => setTimeout(r, 50));
    document.querySelectorAll<HTMLElement>(".xterm *").forEach((el) => el.click());
    expect(opened).not.toHaveBeenCalled();
    opened.mockRestore();
  });
  it("sends no read_only for a debug container", async () => {
    const user = userEvent.setup();
    open(access({ debug: true }));
    await user.click(screen.getByLabelText(/A debug container/));
    await user.type(screen.getByLabelText("Debug image"), "tools@sha256:abc");
    await user.click(screen.getByRole("button", { name: "Open the terminal" }));
    await waitFor(() => expect(accessApi.open).toHaveBeenCalled());
    expect(vi.mocked(accessApi.open).mock.calls[0][2].read_only).toBeUndefined();
  });
});
