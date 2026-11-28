import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { resetLiveForTests } from "./homeLiveCore";
import { useLivePoll as useLivePollShim } from "./homeLive";

// The hook loads the channel after it mounts: wait for that.
const ready = () => act(async () => { await vi.dynamicImportSettled(); });
function useLivePoll(...a: Parameters<typeof useLivePollShim>) { return useLivePollShim(...a); }

class FakeSource {
  static all: FakeSource[] = [];
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  handlers: Record<string, (e: MessageEvent) => void> = {};
  constructor() { FakeSource.all.push(this); }
  addEventListener(t: string, f: (e: MessageEvent) => void) { this.handlers[t] = f; }
  close() { this.closed = true; }
  send(n: object) { this.handlers.notice?.({ data: JSON.stringify(n) } as MessageEvent); }
}
const last = () => FakeSource.all[FakeSource.all.length - 1];

beforeEach(() => { vi.useFakeTimers(); FakeSource.all = []; resetLiveForTests(() => new FakeSource()); });
afterEach(() => { resetLiveForTests(); vi.useRealTimers(); });

describe("the live channel", () => {
  it("is one connection for every reader on the page, closed when the last one leaves", async () => {
    const a = renderHook(() => useLivePoll(["run"], () => {}, 1000));
    await ready();
    const b = renderHook(() => useLivePoll(["launch"], () => {}, 1000));
    await ready();
    expect(FakeSource.all).toHaveLength(1);
    a.unmount();
    expect(FakeSource.all[0].closed).toBe(false);
    b.unmount();
    expect(FakeSource.all[0].closed).toBe(true);
  });

  it("reconnects with a growing wait, says it is down after three failures, and keeps trying", async () => {
    const { result } = renderHook(() => useLivePoll(["run"], () => {}, 1000));
    await ready();
    expect(result.current).toBe("connecting");
    act(() => last().onerror?.());
    act(() => { vi.advanceTimersByTime(2000); });
    expect(FakeSource.all).toHaveLength(2); // the first wait is about a second
    act(() => last().onerror?.());
    act(() => { vi.advanceTimersByTime(1900); });
    expect(FakeSource.all).toHaveLength(2); // the second is about two
    act(() => { vi.advanceTimersByTime(1000); });
    expect(FakeSource.all).toHaveLength(3);
    act(() => last().onerror?.());
    expect(result.current).toBe("down");
    act(() => { vi.advanceTimersByTime(5000); });
    expect(FakeSource.all).toHaveLength(4);
    act(() => last().onopen?.());
    expect(result.current).toBe("live");
  });

  it("reads again on a matching notice only, once for several, and by timer only while the channel is down", async () => {
    const reload = vi.fn();
    const { result } = renderHook(() => useLivePoll(["clearance"], reload, 5000));
    await ready();
    act(() => last().onopen?.());
    expect(result.current).toBe("live");
    act(() => { vi.advanceTimersByTime(20000); });
    expect(reload).not.toHaveBeenCalled(); // live: no refresh timer
    act(() => last().send({ topic: "launch", run_id: "r", project: "p" }));
    act(() => { vi.advanceTimersByTime(500); });
    expect(reload).not.toHaveBeenCalled(); // not a thing this reads
    act(() => { last().send({ topic: "clearance", run_id: "r", project: "p" }); last().send({ topic: "clearance", run_id: "s", project: "p" }); });
    act(() => { vi.advanceTimersByTime(500); });
    expect(reload).toHaveBeenCalledTimes(1);
    // After a break the channel opens again: whatever changed meanwhile is read.
    act(() => last().onerror?.());
    act(() => { vi.advanceTimersByTime(2000); });
    act(() => last().onopen?.());
    act(() => { vi.advanceTimersByTime(500); });
    expect(reload).toHaveBeenCalledTimes(2);
    for (let i = 0; i < 3; i++) act(() => last().onerror?.());
    expect(result.current).toBe("down");
    reload.mockClear();
    act(() => { vi.advanceTimersByTime(5000); });
    expect(reload).toHaveBeenCalled(); // fallback: polling
  });

  it("falls back to polling when there is no EventSource at all", async () => {
    resetLiveForTests(() => null);
    const reload = vi.fn();
    const { result } = renderHook(() => useLivePoll(["run"], reload, 1000));
    await ready();
    expect(result.current).toBe("down");
    act(() => { vi.advanceTimersByTime(3100); });
    expect(reload).toHaveBeenCalledTimes(3);
  });
});
