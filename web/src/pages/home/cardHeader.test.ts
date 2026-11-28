import { describe, expect, it } from "vitest";
import { readSource } from "../../test/readSource";
const css = readSource("src/pages/home/home.css");
const dash = readSource("src/dash/dash.css");

// jsdom does not lay anything out, so the rules that keep a card's header from overlapping are read as text.

describe("the header of a Home card", () => {
  it("wraps instead of overlapping, and the scope select is never cut to a fixed width", () => {
    expect(css).toMatch(/\.wh \{[^}]*flex-wrap: wrap/);
    expect(css).not.toMatch(/\.wscope \{[^}]*max-width: 11em/);
  });
  it("gives the title its own line only in a narrow card that has a scope select, and adds no blank band to the others", () => {
    expect(css).toMatch(/\.w \{ container: w \/ inline-size/);
    expect(css).toMatch(/@container w \(max-width: [\d.]+rem\) \{ \.wh:has\(\.wscope\) h2 \{ flex-basis: 100%/);
    expect(css).not.toMatch(/@container[^}]*min-height/);
  });
  it("lets the title of a row on the shared shell take two lines instead of cutting it to one", () => {
    expect(dash).toMatch(/\.wd \.wtx b \{[^}]*white-space: normal/);
  });
});

describe("the card sizes the repository pages draw in .hgrid", () => {
  it("are still defined in the stylesheet the Overview page imports, with their tablet and phone overrides", () => {
    expect(readSource("src/pages/repo/OverviewPage.tsx")).toMatch(/import "\.\.\/home\/home\.css"/);
    expect(css).toMatch(/\.w\.s \{ grid-column: span 1; \} \.w\.m \{ grid-column: span 2; \} \.w\.l \{ grid-column: span 4; \}/);
    expect(css).toMatch(/max-width: 1100px\) \{[^@]*\.w\.l \{ grid-column: span 2; \}/);
    expect(css).toMatch(/max-width: 640px\) \{[^@]*\.w\.s, \.w\.m, \.w\.l \{ grid-column: span 1; \}/);
  });
});
