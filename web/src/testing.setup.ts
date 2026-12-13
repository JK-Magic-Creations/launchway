// Run before every test file: each test starts on a clean page, at the address /, with no stored preference, and an hour after
// the one before, so that nothing a test confirmed is still recent in the next (a step-up counts as recent for seconds).
import { cleanup } from "@testing-library/react";
import { afterEach, beforeEach, vi } from "vitest";

const realNow = Date.now.bind(Date);
let later = 0;

beforeEach(() => {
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
