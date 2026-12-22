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

  it("an address that names every line draws one page of them, and the next on request", () => {
    window.history.replaceState(null, "", "#L1-L9999999");
    const { container } = render(<CodeLines path="a.txt" text={"x\n".repeat(5010)} />);
    expect(container.querySelectorAll("li")).toHaveLength(5000);
    fireEvent.click(screen.getByText("Show more lines"));
    expect(container.querySelectorAll("li")).toHaveLength(5010);
    expect(screen.queryByText("Show more lines")).toBeNull();
  });

  it("an address far down draws the page that holds the line, and the earlier ones on request", () => {
    window.history.replaceState(null, "", "#L100001");
    const { container } = render(<CodeLines path="a.txt" text={"x\n".repeat(100_010)} />);
    expect(container.querySelectorAll("li")).toHaveLength(10);
    expect(container.querySelector("li")?.id).toBe("L100001");
    expect(container.querySelector("li.marked")?.id).toBe("L100001");
    expect(container.querySelector("ol")?.className).toBe("code-lines wide huge");
    fireEvent.click(screen.getByText("Show earlier lines"));
    expect(container.querySelector("li")?.id).toBe("L95001");
  });

  it("an address past the end of the file draws its first page", () => {
    window.history.replaceState(null, "", "#L500000");
    const { container } = render(<CodeLines path="a.txt" text={"x\n".repeat(10)} />);
    expect(container.querySelector("li")?.id).toBe("L1");
  });

  it("follows an address that changes to a line of another page", () => {
    const { container } = render(<CodeLines path="a.txt" text={"x\n".repeat(5010)} />);
    act(() => {
      window.history.replaceState(null, "", "#L5005");
      window.dispatchEvent(new Event("hashchange"));
    });
    expect(container.querySelector("li")?.id).toBe("L5001");
  });
});
