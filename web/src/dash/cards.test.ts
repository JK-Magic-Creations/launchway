import { describe, expect, it } from "vitest";
import { readSource } from "../test/readSource";
const css = readSource("src/dash/dash.css");
const dash = css;

// jsdom does not lay anything out, so the rules that keep a card's header from overlapping are read as text.

describe("the header of a widget card", () => {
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

describe("the repository pages' cards", () => {
  it("are drawn with this stylesheet's card family and laid out by the repository stylesheet's own grid", () => {
    expect(readSource("src/pages/repo/OverviewPage.tsx")).toMatch(/import "\.\.\/\.\.\/dash\/dash\.css"/);
    const ov = readSource("src/pages/repo/overview.css");
    expect(ov).toMatch(/\.ov-grid \{ display: grid/);
    expect(ov).toMatch(/max-width: 1100px\) \{[^@]*\.ov-grid \{ grid-template-columns: repeat\(2/);
    expect(ov).toMatch(/max-width: 640px\) \{[^@]*\.ov-grid \{ grid-template-columns: minmax\(0, 1fr\)/);
  });
});
