import { describe, expect, it } from "vitest";
import { linesOf, plain } from "./log.ts";

// The server never sends an ESC, a BEL or a carriage return: it replaces every control character but the line feed and the tab (and
// DEL and the C1 controls) with U+FFFD, one for each (modules/pipelines/bytes.go, plainText). Each test here writes what a program
// printed, runs it through the same rule, and checks what the page draws.

/** serverText is the text of a log as the server sends it: the rule of plainText. */
function serverText(printed: string): string {
  return [...printed]
    .map((c) => {
      const code = c.codePointAt(0) ?? 0;
      return c !== "\n" && c !== "\t" && (code < 0x20 || (code >= 0x7f && code <= 0x9f)) ? "\uFFFD" : c;
    })
    .join("");
}

/** drawn is the lines of a log the page draws, from what a program printed. */
const drawn = (printed: string): readonly string[] => linesOf(plain(serverText(printed)));

const ESC = "\u001b";
const BEL = "\u0007";
const ST = `${ESC}\\`;

describe("the rule of the server", () => {
  it("replaces the escape, the bell and the carriage return, and nothing else that is printed", () => {
    expect(serverText(`a${ESC}[0m${BEL}\r\n\tb\u0085\u007f`)).toBe("a\uFFFD[0m\uFFFD\uFFFD\n\tb\uFFFD\uFFFD");
  });
});

describe("a log as the server sends it", () => {
  it("removes a color and a cursor move", () => {
    expect(drawn(`${ESC}[1;31mred${ESC}[0m ok\n${ESC}[2Kline\n${ESC}[?25lhidden cursor\n`)).toEqual([
      "red ok",
      "line",
      "hidden cursor",
    ]);
  });

  it("removes a title set by a program and keeps every line after it", () => {
    expect(drawn(`step 1\n${ESC}]0;building${BEL}\nstep 2 secret thing\nstep 3\n`)).toEqual([
      "step 1",
      "",
      "step 2 secret thing",
      "step 3",
    ]);
    // The same text exactly as the server sends it.
    expect(linesOf(plain("step 1\n\uFFFD]0;building\uFFFD\nstep 2 secret thing\nstep 3\n"))).toEqual([
      "step 1",
      "",
      "step 2 secret thing",
      "step 3",
    ]);
  });

  it("never lets a title that is not ended hide the lines after it", () => {
    const lines = drawn(`one\n${ESC}]0;never ended\ntwo\nthree\n`);
    expect(lines).toHaveLength(4);
    expect(lines.slice(2)).toEqual(["two", "three"]);
    expect(lines[1]).toContain("never ended");
    expect(drawn(`${ESC}]0;a\n${ESC}]0;b${BEL}x\ny\n`).slice(-2)).toEqual(["x", "y"]);
  });

  it("never lets a title that is not ended on its line reach a mark on a later line and eat what lies between", () => {
    const sent = "one\n\uFFFD]0;oops\nsecret line\nprogress\uFFFD50%\nlast\n";
    expect(linesOf(plain(sent))).toEqual(["one", "\uFFFD]0;oops", "secret line", "progress\uFFFD50%", "last"]);
    expect(linesOf(plain("\uFFFD]8;;https://example.com\nmore text\n\uFFFD]8;;\uFFFD\n"))).toEqual([
      "\uFFFD]8;;https://example.com",
      "more text",
      "",
    ]);
  });

  it("keeps the text of a compiler's link to a place in a file", () => {
    const link = `${ESC}]8;;file:///src/main.c${ST}src/main.c:3:1${ESC}]8;;${ST}: error: expected ';'`;
    const [line] = drawn(`${link}\nnext\n`);
    expect(line).toContain("src/main.c:3:1");
    expect(line).toContain("error: expected ';'");
    expect(line).not.toContain("file:///");
    expect(drawn(`${link}\nnext\n`)[1]).toBe("next");
    const belled = `${ESC}]8;;https://example.com${BEL}docs${ESC}]8;;${BEL} are here`;
    expect(drawn(belled)).toEqual(["docs are here"]);
  });

  it("keeps a letter after a mark that is not an escape", () => {
    expect(drawn(`Caf${ESC}S ok`)).toEqual(["Caf\uFFFDS ok"]);
    expect(plain("Caf\uFFFDS ok")).toBe("Caf\uFFFDS ok");
    expect(plain("a\uFFFD[Hello\uFFFDHi")).toBe("a\uFFFD[Hello\uFFFDHi");
    expect(plain("\uFFFD[12:30:01] building")).toBe("\uFFFD[12:30:01] building");
    expect(plain("\uFFFD]x not a title\uFFFD")).toBe("\uFFFD]x not a title\uFFFD");
  });

  it("shows a line a program wrote over itself, mark and all, and loses none of it", () => {
    expect(drawn("10%\r50%\r100%\ndone\n")).toEqual(["10%\uFFFD50%\uFFFD100%", "done"]);
  });

  it("keeps the lines of a text with Windows line endings", () => {
    expect(drawn("one\r\ntwo\r\n")).toEqual(["one\uFFFD", "two\uFFFD"]);
  });

  it("never removes a line break", () => {
    expect(drawn(`a${ESC}[0m\nb${ESC}]0;t${BEL}\nc\n${ESC}\n${BEL}\nd`)).toHaveLength(6);
  });
});

describe("a terminal's own escapes, which the server never sends (defence in depth)", () => {
  it("removes a color, a title and a link written with the real characters", () => {
    expect(plain(`${ESC}[2K${ESC}[1;31mA${ESC}[0m`)).toBe("A");
    expect(plain(`${ESC}]0;title${BEL}after`)).toBe("after");
    expect(plain(`${ESC}]8;;x${ST}text${ESC}]8;;${ST}`)).toBe("text");
  });

  it("does not let a title with no end go past its line", () => {
    expect(plain(`${ESC}]0;title\nnext\n`)).toBe("0;title\nnext\n");
  });

  it("removes any other control character but the line feed, the tab and the carriage return", () => {
    expect(plain(`a\u0000b\u007f\tc${ESC}`)).toBe("ab\tc");
  });

  it("shows the last write of a line that wrote over itself, as a terminal would", () => {
    expect(linesOf("10%\r50%\r100%\ndone\n")).toEqual(["100%", "done"]);
    expect(linesOf("a\r\nb\r\n")).toEqual(["a", "b"]);
    expect(linesOf("")).toEqual([]);
    expect(linesOf("one")).toEqual(["one"]);
  });
});

describe("whatever a program prints", () => {
  /** A small deterministic source of numbers, so that a failure can be run again. */
  function source(seed: number): () => number {
    let n = seed;
    return () => {
      n = (Math.imul(n, 1664525) + 1013904223) >>> 0;
      return n / 2 ** 32;
    };
  }
  const alphabet = "abcXYZ019 .,:;_/-[]()%#<>{}!?@~\\";
  const marks = [
    "\uFFFD]0;title\uFFFD",
    "\uFFFD]8;;https://example.com/a?b=1\uFFFD\\",
    "\uFFFD[1;31m",
    "\uFFFD[0m",
    "\uFFFD[2K",
    "\uFFFD[?25h",
    "\uFFFD",
    "\uFFFD]0;never ended",
    "\uFFFD[",
    "\uFFFD]",
  ];

  /** printed is a program's output of random lines with marks between and after them, from a seed. */
  function printed(seed: number): { readonly lines: readonly string[]; readonly text: string } {
    const next = source(seed);
    const pick = <T>(of: readonly T[]): T => of[Math.floor(next() * of.length)] as T;
    const chance = (p: number, text: string): string => (next() < p ? text : "");
    const lines = Array.from({ length: 1 + Math.floor(next() * 12) }, () => {
      // A line starts with a letter, so that a mark in front of it is never the start of something it might be.
      const body = Array.from({ length: Math.floor(next() * 30) }, () => pick([...alphabet])).join("");
      return pick([..."abcXYZ"]) + body;
    });
    const text = lines
      .map(
        (line) =>
          `${chance(0.5, pick(marks.slice(0, 7)))}${line}${chance(0.5, pick(marks))}\n${chance(0.3, `${pick(marks)}\n`)}`,
      )
      .join("");
    return { lines, text };
  }

  it("shows every printable line it wrote, in order, whatever escapes are interleaved with the lines", () => {
    for (let seed = 1; seed <= 300; seed += 1) {
      const { lines, text } = printed(seed);
      const out = linesOf(plain(text));
      let at = 0;
      for (const line of lines) {
        const found = out.findIndex((o, i) => i >= at && o.includes(line));
        expect(found, `seed ${seed}: ${JSON.stringify(line)} in ${JSON.stringify(out)}`).toBeGreaterThanOrEqual(at);
        at = found + 1;
      }
    }
  });
});
