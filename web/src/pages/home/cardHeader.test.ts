import { describe, expect, it } from "vitest";
import { readSource } from "../../test/readSource";
const css = readSource("src/pages/home/home.css");

// jsdom does not lay anything out, so the rules that keep a card's header from overlapping are read as text.

describe("the header of a Home card", () => {
  it("wraps instead of overlapping, and the scope select is never cut to a fixed width", () => {
    expect(css).toMatch(/\.wh \{[^}]*flex-wrap: wrap/);
    expect(css).not.toMatch(/\.wscope \{[^}]*max-width: 11em/);
  });
  it("gives a narrow card the same two-line header as every other narrow card", () => {
    expect(css).toMatch(/\.w \{ container: w \/ inline-size/);
    expect(css).toMatch(/@container w \(max-width: [\d.]+rem\) \{ \.wh \{ min-height: [\d.]+rem;/);
  });
  it("lets a Needs you title take two lines instead of cutting it to one", () => {
    expect(css).toMatch(/\.wneeds \.wtx b \{[^}]*white-space: normal/);
  });
});
