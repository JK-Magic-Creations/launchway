import { act, cleanup, fireEvent, render, renderHook, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { useKeyset } from "../app/useKeyset.ts";
import { Running, RunsTab } from "./RunsTab.tsx";
import type { Flight, FlightStep } from "./reads.ts";
import { useChecked, type Validate } from "./useChecked.ts";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const flight = (number: number, status: Flight["status"], ref = "main") =>
  ({
    id: `f${number}`,
    number,
    status,
    ref,
    started_by: { kind: "person", id: "p" },
    created_at: "2026-03-01T10:00:00Z",
  }) as Flight;

type List = ReturnType<typeof useKeyset<Flight>>;
const list = (extra: object = {}) =>
  ({
    state: "done",
    items: [],
    more: false,
    reading: false,
    failed: null,
    readMore: () => undefined,
    ...extra,
  }) as List;

const rows = () =>
  within(screen.getByRole("list", { name: /^Runs of/ }))
    .getAllByRole("link")
    .map((l) => l.textContent?.slice(0, 5));

describe("the runs filtered", () => {
  const runs = [flight(3, "running"), flight(2, "failed", "release"), flight(1, "succeeded")];

  it("shows the runs of a result and of a branch, and says when none matches", () => {
    render(<RunsTab name="p" list={list({ more: true })} runs={runs} onAgain={() => undefined} />);
    expect(rows()).toEqual(["Run 3", "Run 2", "Run 1"]);
    expect(screen.getByText("Filters look at the runs shown so far.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Running" }));
    expect(rows()).toEqual(["Run 3"]);
    fireEvent.click(screen.getByRole("button", { name: "Failed" }));
    expect(rows()).toEqual(["Run 2"]);
    fireEvent.change(screen.getByLabelText("Branch or tag"), { target: { value: "main" } });
    expect(screen.getByRole("heading", { name: "No run matches" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "All" }));
    expect(rows()).toEqual(["Run 3", "Run 1"]);
  });

  it("says a queued run waits, and how many steps of a running one are over", async () => {
    const step = (name: string, status: string) => ({ step: name, attempt: 1, status });
    const steps = [step("a", "succeeded"), step("b", "running")] as unknown[] as FlightStep[];
    const source = { steps: () => Promise.resolve({ items: steps, more: false }) };
    render(<Running source={source} pipeline="p" flight={flight(3, "running")} />);
    expect(await screen.findByText(/is running: 1 of 2 steps are over/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "Watch it" }).getAttribute("href")).toContain("/pipelines/p/runs/3");
    cleanup();
    const none = { steps: () => Promise.resolve({ items: [], more: false }) };
    render(<Running source={none} pipeline="p" flight={flight(4, "queued")} />);
    expect(screen.getByText(/Run 4 is waiting to start\./)).toBeTruthy();
  });
});

describe("asking the server about a text", () => {
  it("asks at once, then after the typing stops, and drops the answer to a text that is gone", async () => {
    vi.useFakeTimers();
    const answers: ((ok: boolean) => void)[] = [];
    const validate = vi.fn(
      () =>
        new Promise<never>((resolve, reject) => {
          answers.push((ok) => (ok ? resolve({ valid: true, problems: [] } as never) : reject(new Error("no"))));
        }),
    );
    const { result, rerender } = renderHook(({ text }) => useChecked(validate as Validate, text), {
      initialProps: { text: "a" },
    });
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(validate).toHaveBeenCalledTimes(1);
    rerender({ text: "b" });
    await act(async () => answers[0]?.(true));
    expect(result.current.state).toBe("checking");
    await act(() => vi.advanceTimersByTimeAsync(600));
    rerender({ text: "c" });
    await act(async () => answers[1]?.(false));
    expect(result.current.state).toBe("checking");
    await act(() => vi.advanceTimersByTimeAsync(600));
    await act(async () => answers[2]?.(true));
    expect(result.current).toMatchObject({ state: "done", text: "c" });
  });
});
