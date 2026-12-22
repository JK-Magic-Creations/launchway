import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { highlight, languageOf } from "./highlight.ts";
import { markedIn } from "./lineMarks.ts";
import { targetOf } from "./links.ts";
import { Markdown } from "./Markdown.tsx";

afterEach(() => {
  cleanup();
});

const place = { repository: "payments", ref: "v1", folder: "docs", folders: new Set(["docs/img"]) };

function draw(text: string) {
  return render(<Markdown text={text} place={place} />).container;
}

const hrefs = (c: HTMLElement) => [...c.querySelectorAll("a")].map((a) => a.getAttribute("href"));

describe("a document of a repository", () => {
  it("never turns the author's text into an element, and loads nothing", () => {
    const c = draw(
      "<script>alert(1)</script> <img src=x onerror=alert(1)> **bold** and `code` ![a](https://x.test/p.png)",
    );
    expect(c.querySelector("script")).toBeNull();
    expect(c.querySelector("img")).toBeNull();
    expect(c.textContent).toContain("<script>alert(1)</script>");
    expect(c.querySelector("strong")?.textContent).toBe("bold");
    expect(c.querySelector("code")?.textContent).toBe("code");
    expect(c.querySelector("a")?.textContent).toBe("[picture: a]");
  });

  it("follows web and mail addresses without handing over the page, and no other scheme or host", () => {
    const c = draw(
      "[ok](https://x.test/a) [bad](javascript:alert(1)) [d](data:text/html,x) [host](//evil.test/x) [b](\\\\evil.test) [m](mailto:a@x.test) <https://x.test/b> see https://x.test/c.",
    );
    expect(hrefs(c)).toEqual(["https://x.test/a", "mailto:a@x.test", "https://x.test/b", "https://x.test/c"]);
    for (const a of c.querySelectorAll("a")) {
      expect(a.getAttribute("rel")).toBe("noopener noreferrer nofollow");
    }
  });

  it("opens the files and folders it names in the repository, at the ref read, and never above the top", () => {
    const c = draw("[a](a.go) [up](../README.md#x) [dir](img) [s](sub/) [out](../../x) [top](#Two%20words)");
    expect(hrefs(c)).toEqual([
      "/repositories/payments?ref=v1&file=docs%2Fa.go",
      "/repositories/payments?ref=v1&file=README.md",
      "/repositories/payments?ref=v1&path=docs%2Fimg",
      "/repositories/payments?ref=v1&path=docs%2Fsub",
      "#md-two-words",
    ]);
    expect(targetOf("x.md", null)).toBeNull();
  });

  it("draws blocks, with headings that skip no level", () => {
    const c = draw(
      "## Title\n\n#### Deep\n\n- one\n  goes on\n- two\n\n1. first\n\n> quoted\n\n<!-- hidden -->\n\n```go\nfunc f() {}\n```\n\n| A | B |\n|---|--:|\n| `x|y` | [l](a) |\n\n```\nnever closed",
    );
    expect([...c.querySelectorAll("h3, h4, h5, h6")].map((h) => h.tagName)).toEqual(["H3", "H4"]);
    expect([...c.querySelectorAll("ul li")].map((l) => l.textContent)).toEqual(["one goes on", "two"]);
    expect(c.querySelectorAll("ol li")).toHaveLength(1);
    expect(c.querySelector("blockquote")?.textContent).toBe("quoted");
    expect(c.textContent).not.toContain("hidden");
    expect(c.querySelector(".syn-keyword")?.textContent).toBe("func");
    expect([...c.querySelectorAll("td")].map((d) => d.textContent)).toEqual(["x|y", "l"]);
    expect(c.textContent).toContain("never closed");
  });

  it("ends on every line, and stays quick on hostile text", () => {
    const started = Date.now();
    draw(`\`\`\`a b c\ntext\n\n${"[".repeat(4000)}\n\n${"*a ".repeat(4000)}\n\n${"](".repeat(2000)}\n\n#\n\n-\n\n|`);
    expect(Date.now() - started).toBeLessThan(5000);
  });
});

describe("highlighting", () => {
  it("names a language by file name, and an unknown one none", () => {
    expect(languageOf("cmd/main.go")).toBe("go");
    expect(languageOf("Makefile")).toBe("mk");
    expect(languageOf("notes.xyz")).toBe("");
    expect(languageOf("a.constructor")).toBe("");
    expect(highlight(["a < b"], "")[0]).toEqual([{ kind: "", text: "a < b" }]);
  });

  it("splits comments, strings, numbers and words, and keeps a comment open across lines", () => {
    const r = highlight(["func f() { return 42 } // done", "/* open", 'still */ x := "a\\"b"'], "go");
    expect(r[0]).toContainEqual({ kind: "keyword", text: "func" });
    expect(r[0]).toContainEqual({ kind: "number", text: "42" });
    expect(r[0]?.at(-1)).toEqual({ kind: "comment", text: "// done" });
    expect(r[1]?.[0]?.kind).toBe("comment");
    expect(r[2]?.[0]).toEqual({ kind: "comment", text: "still */" });
    expect(r[2]).toContainEqual({ kind: "string", text: '"a\\"b"' });
  });

  it("never loses or invents a character", () => {
    const text = ['<script>alert("x")</script>', "# not code", "'unterminated", '""" long', "x".repeat(3000)];
    for (const name of ["html", "py", "go", "json", "sh"]) {
      expect(highlight(text, name).map((l) => l.map((run) => run.text).join(""))).toEqual(text);
    }
  });
});

describe("the lines an address points at", () => {
  it("are one line or a stretch", () => {
    expect(markedIn("#L5")).toEqual({ from: 5, to: 5 });
    expect(markedIn("#L9-L3")).toEqual({ from: 3, to: 9 });
    expect(markedIn("#md-x")).toBeNull();
  });
});
