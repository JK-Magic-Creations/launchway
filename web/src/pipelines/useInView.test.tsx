import { act, cleanup, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useInView } from "./useInView.ts";

function Probe() {
  const [ref, seen, visible] = useInView();
  return (
    <p ref={ref} data-testid="probe">
      {seen ? "seen" : "not seen"}
      {visible ? ", in view" : ""}
    </p>
  );
}

describe("useInView", () => {
  it("waits until the element comes into view, then stays seen, and says whether it is in view now", () => {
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
    expect(screen.getByTestId("probe").textContent).toBe("seen, in view");
    act(() => report([{ isIntersecting: false } as IntersectionObserverEntry], {} as IntersectionObserver));
    expect(screen.getByTestId("probe").textContent).toBe("seen");
    cleanup();
    expect(disconnect).toHaveBeenCalled();
  });

  it("counts every element as seen where the browser cannot tell", () => {
    vi.stubGlobal("IntersectionObserver", undefined);
    render(<Probe />);
    expect(screen.getByTestId("probe").textContent).toBe("seen, in view");
  });
});
