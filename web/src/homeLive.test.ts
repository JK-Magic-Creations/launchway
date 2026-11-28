import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { onNotice, resetLiveForTests, useLivePoll, useLiveState } from "./homeLive";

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

beforeEach(() => { vi.useFakeTimers(); FakeSource.all = []; resetLiveForTests(() => new FakeSource()); });
afterEach(() => { resetLiveForTests(); vi.useRealTimers(); });

describe("the live channel", () => {
  it("hands a notice to whoever listens, once for the whole page", () => {
    const got: string[] = [];
    const off1 = onNotice((n) => got.push("a" + n.topic));
    const off2 = onNotice((n) => got.push("b" + n.topic));
    expect(FakeSource.all).toHaveLength(1);
    FakeSource.all[0].send({ topic: "run", run_id: "r", project: "p" });
    expect(got).toEqual(["arun", "brun"]);
    off1(); off2();
    expect(FakeSource.all[0].closed).toBe(true);
  });

  it("reconnects with a growing wait, and says it is down after three failures", () => {
    const { result } = renderHook(() => useLiveState());
    const off = onNotice(() => {});
    expect(result.current).toBe("connecting");
    act(() => FakeSource.all[0].onerror?.());
    expect(FakeSource.all).toHaveLength(1);
    act(() => { vi.advanceTimersByTime(2000); });
    expect(FakeSource.all).toHaveLength(2); // the first wait is about a second
    act(() => FakeSource.all[1].onerror?.());
    act(() => { vi.advanceTimersByTime(3000); });
    expect(FakeSource.all).toHaveLength(3);
    act(() => FakeSource.all[2].onerror?.());
    expect(result.current).toBe("down");
    act(() => { vi.advanceTimersByTime(6000); });
    expect(FakeSource.all).toHaveLength(4); // it keeps trying
    act(() => FakeSource.all[3].onopen?.());
    expect(result.current).toBe("live");
    off();
  });

  it("reads again on a matching notice only, and by timer only while the channel is down", () => {
    const reload = vi.fn();
    const { result } = renderHook(() => useLivePoll(["clearance"], reload, 5000));
    act(() => FakeSource.all[0].onopen?.());
    expect(result.current).toBe("live");
    act(() => { vi.advanceTimersByTime(20000); });
    expect(reload).not.toHaveBeenCalled(); // live: no refresh timer
    act(() => FakeSource.all[0].send({ topic: "launch", run_id: "r", project: "p" }));
    act(() => { vi.advanceTimersByTime(500); });
    expect(reload).not.toHaveBeenCalled(); // not a thing this reads
    act(() => { FakeSource.all[0].send({ topic: "clearance", run_id: "r", project: "p" }); FakeSource.all[0].send({ topic: "clearance", run_id: "s", project: "p" }); });
    act(() => { vi.advanceTimersByTime(500); });
    expect(reload).toHaveBeenCalledTimes(1); // two notices together, one read
    for (let i = 0; i < 3; i++) act(() => FakeSource.all[FakeSource.all.length - 1].onerror?.());
    expect(result.current).toBe("down");
    reload.mockClear();
    act(() => { vi.advanceTimersByTime(5000); });
    expect(reload).toHaveBeenCalled(); // fallback: polling
  });

  it("falls back to polling when there is no EventSource at all", () => {
    resetLiveForTests(() => null);
    const reload = vi.fn();
    const { result } = renderHook(() => useLivePoll(["run"], reload, 1000));
    expect(result.current).toBe("down");
    act(() => { vi.advanceTimersByTime(3100); });
    expect(reload).toHaveBeenCalledTimes(3);
  });
});
