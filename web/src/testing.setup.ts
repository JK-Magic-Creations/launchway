// Run before every test file: each test starts on a clean page, at the address /, with no stored preference, and an hour after
// the one before, so that nothing a test confirmed is still recent in the next (a step-up counts as recent for seconds).
import { cleanup, configure } from "@testing-library/react";
import { afterEach, beforeEach, vi } from "vitest";

// A page that is loaded when it is first opened (the pages of the API, the trail and the operator) takes longer than a second the first
// time in a loaded test run.
configure({ asyncUtilTimeout: 5000 });

const realNow = Date.now.bind(Date);
let later = 0;

// A list reads each row when it comes into view: here every row comes into view as soon as it is watched.
class InstantlySeen implements IntersectionObserver {
  readonly root = null;
  readonly rootMargin = "";
  readonly scrollMargin = "";
  readonly thresholds: readonly number[] = [];
  private readonly callback: IntersectionObserverCallback;
  constructor(callback: IntersectionObserverCallback) {
    this.callback = callback;
  }
  observe(el: Element): void {
    this.callback([{ isIntersecting: true, target: el } as IntersectionObserverEntry], this);
  }
  unobserve(): void {
    // Nothing was kept to let go of.
  }
  disconnect(): void {
    // Nothing was kept to let go of.
  }
  takeRecords(): IntersectionObserverEntry[] {
    return [];
  }
}

beforeEach(() => {
  vi.stubGlobal("IntersectionObserver", InstantlySeen);
  later += 3_600_000;
  const offset = later;
  vi.spyOn(Date, "now").mockImplementation(() => realNow() + offset);
});

afterEach(() => {
  cleanup();
  window.history.replaceState(null, "", "/");
  window.localStorage.clear();
  delete document.documentElement.dataset.theme;
});
