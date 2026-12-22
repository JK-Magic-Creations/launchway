// A repository's documents and files are someone else's. These give the renderer and the highlighter the text made to cost the most,
// half a mebibyte of each, and hold what is drawn to a bound.
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { CodeLines } from "./CodeLines.tsx";
import { highlight } from "./highlight.ts";
import { Markdown } from "./Markdown.tsx";

afterEach(() => {
  cleanup();
  window.history.replaceState(null, "", "/");
});

const size = 512 * 1024;
const fill = (unit: string) => unit.repeat(Math.ceil(size / unit.length)).slice(0, size);
const many = (lines: string) => fill(`${lines}\n`);

const hostile: Readonly<Record<string, string>> = {
  "dashes that are no divider": `a|b\n${"-".repeat(size)}x`,
  "a divider that goes on and on": `a|b\n|${"-".repeat(4990)}x`.concat("\n", many(`a|b\n|${"-".repeat(4990)}x`)),
  "links that never close": fill("[a](                    "),
  "links that never close, on lines": many(`[a](${" ".repeat(4990)}`),
  stars: many("*".repeat(4999)),
  underscores: many("_".repeat(4999)),
  backticks: many("`".repeat(4999)),
  quotes: many("> > > > > > > > >"),
  "a heading of spaces": `#${" ".repeat(size)}\u2028`,
  "nested lists": many("- - - - - a\n  - b\n    - c"),
  "marks in marks": many(`**[![a](b) *c* \`d\`](e)** ${"<http://a> ".repeat(20)}`),
  "a wide table": `${"|a".repeat(2400)}|\n${"|-".repeat(2400)}|\n${many("|x".repeat(2400))}`,
  "a long table": `${"|a".repeat(32)}|\n${"|-".repeat(32)}|\n${many("|")}`,
  "many code blocks": many("```go\nfunc f() { return 1 }\n```"),
  "many comments": fill("<!--"),
};

describe("text made to cost the most", () => {
  it("is drawn within a bound on elements, all of it in far less than a minute", () => {
    const began = performance.now();
    for (const [name, text] of Object.entries(hostile)) {
      const { container } = render(<Markdown text={text} place={null} />);
      expect(container.querySelectorAll("*").length, name).toBeLessThan(45_000);
      cleanup();
    }
    expect(performance.now() - began).toBeLessThan(60_000);
  }, 90_000);

  it("says that the rest is plain text, and keeps all of it", () => {
    const { container } = render(<Markdown text={`${"a\n\n".repeat(20_000)}the end`} place={null} />);
    expect(screen.getByRole("note").textContent).toContain("shown as plain text");
    expect(container.textContent).toContain("the end");
  });

  it("colors a bounded number of runs, and leaves the rest of the lines whole", () => {
    const lines = Array.from({ length: 1000 }, () => "a 1 ".repeat(400));
    const runs = highlight(lines, "go");
    expect(runs.reduce((n, l) => n + l.length, 0)).toBeLessThan(105_000);
    expect(runs[999]).toEqual([{ kind: "", text: lines[999] }]);
  });

  // The lines drawn at a time are few here: what is held is which are drawn, and five thousand of them cost seconds a time.
  const lines = (n: number) => "x\n".repeat(n);
  const drawn = (c: HTMLElement) => [...c.querySelectorAll("li")].map((l) => l.id);

  it("draws one page of a long file, and the next on request", () => {
    const { container } = render(<CodeLines path="a.txt" text={lines(120)} page={50} />);
    expect(drawn(container)).toHaveLength(50);
    expect(screen.getByText("The first 50 of 120 lines are shown.")).toBeTruthy();
    fireEvent.click(screen.getByText("Show more lines"));
    expect(screen.getByText("The first 100 of 120 lines are shown.")).toBeTruthy();
    fireEvent.click(screen.getByText("Show more lines"));
    expect(drawn(container)).toHaveLength(120);
    expect(screen.queryByText("Show more lines")).toBeNull();
  });

  it("an address that names every line draws one page of them", () => {
    window.history.replaceState(null, "", "#L1-L9999999");
    const { container } = render(<CodeLines path="a.txt" text={lines(120)} page={50} />);
    expect(drawn(container)).toHaveLength(50);
  });

  it("an address far down draws the page that holds the line, and the earlier and later ones on request", () => {
    window.history.replaceState(null, "", "#L101");
    const { container } = render(<CodeLines path="a.txt" text={lines(120)} page={50} />);
    expect(drawn(container)[0]).toBe("L101");
    expect(drawn(container)).toHaveLength(20);
    expect(screen.getByText("Lines 101 to 120 of 120 are shown.")).toBeTruthy();
    expect(container.querySelector("li.marked")?.id).toBe("L101");
    fireEvent.click(screen.getByText("Show earlier lines"));
    expect(drawn(container)[0]).toBe("L51");
    cleanup();
    window.history.replaceState(null, "", "#L60");
    const middle = render(<CodeLines path="a.txt" text={lines(120)} page={50} />);
    fireEvent.click(screen.getByText("Show more lines"));
    expect(drawn(middle.container)).toHaveLength(70);
  });

  it("an address past the end of the file draws its first page", () => {
    window.history.replaceState(null, "", "#L500000");
    const { container } = render(<CodeLines path="a.txt" text={lines(10)} />);
    expect(drawn(container)[0]).toBe("L1");
  });

  it("follows an address that changes to a line of another page", () => {
    const { container } = render(<CodeLines path="a.txt" text={lines(120)} page={50} />);
    act(() => {
      window.history.replaceState(null, "", "#L105");
      window.dispatchEvent(new Event("hashchange"));
    });
    expect(drawn(container)[0]).toBe("L101");
  });

  it("fits the gutter to the largest number drawn", () => {
    window.history.replaceState(null, "", "#L100001");
    const { container } = render(<CodeLines path="a.txt" text={lines(100_003)} />);
    expect(container.querySelector("ol")?.className).toBe("code-lines wide huge");
    expect(drawn(container)).toHaveLength(3);
  });
});
