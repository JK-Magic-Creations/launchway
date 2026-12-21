import { act, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useInView } from "./useInView.ts";

function Probe() {
  const [ref, seen] = useInView();
  return (
    <p ref={ref} data-testid="probe">
      {seen ? "seen" : "not seen"}
    </p>
  );
}

describe("useInView", () => {
  it("waits until the element comes into view, then stays seen", () => {
    let report: IntersectionObserverCallback = () => undefined;
    const disconnect = vi.fn();
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        constructor(cb: IntersectionObserverCallback) {
          report = cb;
        }
        observe() {
          // Nothing is watched: the test says when the element comes into view.
        }
        disconnect = disconnect;
      },
    );
    render(<Probe />);
    expect(screen.getByTestId("probe").textContent).toBe("not seen");
    act(() => report([{ isIntersecting: false } as IntersectionObserverEntry], {} as IntersectionObserver));
    expect(screen.getByTestId("probe").textContent).toBe("not seen");
    act(() => report([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver));
    expect(screen.getByTestId("probe").textContent).toBe("seen");
    expect(disconnect).toHaveBeenCalled();
  });

  it("counts every element as seen where the browser cannot tell", () => {
    vi.stubGlobal("IntersectionObserver", undefined);
    render(<Probe />);
    expect(screen.getByTestId("probe").textContent).toBe("seen");
  });
});
