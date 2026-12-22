// A small syntax highlighter. It splits each line into runs of comment, string, number, keyword and plain text. It builds data, never
// markup, so what a file holds cannot become HTML. It does not understand a language, only its lexical shapes.

type Kind = "comment" | "string" | "number" | "keyword" | "tag" | "";
export type Run = { readonly kind: Kind; readonly text: string };

type Language = {
  readonly line: readonly string[];
  readonly block?: readonly [string, string];
  readonly quotes: string;
  readonly words: ReadonlySet<string>;
  readonly tags?: boolean;
  /** Marks that open and close a string over several lines. */
  readonly long?: readonly string[];
};

const set = (s: string) => new Set(s.split(" "));
const c = (words: string, extra: Partial<Language> = {}): Language => ({
  line: ["//"],
  block: ["/*", "*/"],
  quotes: "\"'`",
  words: set(words),
  ...extra,
});
const hash = (words: string, extra: Partial<Language> = {}): Language => ({
  line: ["#"],
  quotes: "\"'",
  words: set(words),
  ...extra,
});
const markup: Language = { line: [], block: ["<!--", "-->"], quotes: "\"'", words: set(""), tags: true };

const script = c(
  "const let var function return if else for while do switch case break continue new this class extends import export from default async await try catch finally throw typeof instanceof in of null undefined true false void delete interface type enum implements public private protected readonly static as",
);
const yaml = hash("true false null yes no");

// A map, not an object: a file named "x.constructor" must not find a language.
const languages = new Map<string, Language>([
  [
    "go",
    c(
      "package import func return if else for range switch case default break continue go defer select chan map struct interface type var const fallthrough goto nil true false iota",
    ),
  ],
  ["js", script],
  ["ts", script],
  ["jsx", script],
  ["tsx", script],
  ["mjs", script],
  ["cjs", script],
  [
    "java",
    c(
      "package import class interface extends implements public private protected static final abstract void int long double float boolean char byte short new return if else for while do switch case default break continue try catch finally throw throws this super null true false enum instanceof synchronized",
    ),
  ],
  [
    "c",
    c(
      "auto break case char const continue default do double else enum extern float for goto if inline int long register return short signed sizeof static struct switch typedef union unsigned void volatile while NULL true false",
    ),
  ],
  [
    "rs",
    c(
      "fn let mut const static struct enum impl trait pub use mod crate self super match if else for while loop break continue return as in ref move async await dyn where type unsafe true false",
      { quotes: '"' },
    ),
  ],
  [
    "cs",
    c(
      "namespace using class struct interface public private protected static void int long string bool new return if else for foreach while do switch case break continue try catch finally throw null true false var async await",
    ),
  ],
  [
    "php",
    c(
      "function class public private protected static return if else elseif foreach for while echo new use namespace null true false array",
      { line: ["//", "#"] },
    ),
  ],
  [
    "py",
    hash(
      "def class return if elif else for while in not and or is import from as with try except finally raise pass break continue lambda None True False yield global nonlocal async await",
      { long: ['"""', "'''"] },
    ),
  ],
  [
    "rb",
    hash(
      "def class module end if elsif else unless while until for in do begin rescue ensure return yield require include nil true false self then case when",
    ),
  ],
  [
    "sh",
    hash(
      "if then else elif fi for while do done case esac function in echo export local return exit set unset source true false",
    ),
  ],
  ["yaml", yaml],
  ["yml", yaml],
  ["toml", hash("true false")],
  ["mk", hash("ifeq ifneq else endif include define endef")],
  ["dockerfile", hash("FROM RUN CMD LABEL EXPOSE ENV ADD COPY ENTRYPOINT VOLUME USER WORKDIR ARG ONBUILD")],
  ["json", { line: [], quotes: '"', words: set("true false null") }],
  [
    "sql",
    {
      line: ["--"],
      block: ["/*", "*/"],
      quotes: "'\"",
      words: set(
        "select from where insert into values update set delete create table drop alter index primary key not null and or join left right inner outer on group by order limit as in is distinct union all case when then else end",
      ),
    },
  ],
  ["css", { line: [], block: ["/*", "*/"], quotes: "\"'", words: set("important") }],
  ["html", markup],
  ["xml", markup],
  ["svg", markup],
]);

const aliases = new Map(
  Object.entries({
    bash: "sh",
    zsh: "sh",
    shell: "sh",
    h: "c",
    cc: "c",
    cpp: "c",
    hpp: "c",
    kt: "java",
    swift: "java",
    scala: "java",
    makefile: "mk",
    gnumakefile: "mk",
    containerfile: "dockerfile",
    htm: "html",
    vue: "html",
    tf: "toml",
    ini: "toml",
    conf: "toml",
    scss: "css",
    less: "css",
    golang: "go",
    javascript: "js",
    typescript: "ts",
    python: "py",
  }),
);

/** languageOf names the language of a file by its name (or of a code block by its word), or "" when it is shown plain. */
export function languageOf(path: string): string {
  const base = (path.split("/").pop() ?? "").toLowerCase();
  const end = base.slice(base.lastIndexOf(".") + 1);
  const name = aliases.get(end) ?? end;
  return languages.has(name) ? name : "";
}

/** A line longer than this is shown plain: a minified file is not worth the time its colors would take. */
const longest = 2000;

const identifier = /[A-Za-z_$][\w$]*/y;
const numeral = /(?:0[xX][0-9a-fA-F_]+|\d[\d_]*(?:\.\d+)?(?:[eE][+-]?\d+)?)/y;

function at(re: RegExp, line: string, i: number): string | null {
  re.lastIndex = i;
  return re.exec(line)?.[0] ?? null;
}

/** What carries from one line to the next: the mark that closes what is still open, and what it is. */
type Open = { readonly end: string; readonly kind: Kind } | null;

type Token = { readonly kind: Kind; readonly length: number; readonly open?: Open };

/** closing takes the rest of an open comment or long string from i. */
function closing(line: string, i: number, open: { readonly end: string; readonly kind: Kind }): Token {
  const end = line.indexOf(open.end, i);
  return end < 0
    ? { kind: open.kind, length: line.length - i, open }
    : { kind: open.kind, length: end + open.end.length - i, open: null };
}

function quoted(line: string, i: number): number {
  const mark = line[i];
  let j = i + 1;
  while (j < line.length && line[j] !== mark) {
    j += line[j] === "\\" ? 2 : 1;
  }
  return Math.min(j + 1, line.length) - i;
}

/** opening finds what starts at i and may run over lines: a block comment or a long string. */
function opening(language: Language, line: string, i: number): Token | null {
  if (language.block !== undefined && line.startsWith(language.block[0], i)) {
    const open = { end: language.block[1], kind: "comment" } as const;
    const rest = closing(line, i + language.block[0].length, open);
    return { ...rest, length: rest.length + language.block[0].length };
  }
  const mark = language.long?.find((m) => line.startsWith(m, i));
  if (mark === undefined) {
    return null;
  }
  const rest = closing(line, i + mark.length, { end: mark, kind: "string" });
  return { ...rest, length: rest.length + mark.length };
}

function token(language: Language, line: string, i: number): Token {
  if (language.line.some((m) => line.startsWith(m, i))) {
    return { kind: "comment", length: line.length - i };
  }
  const long = opening(language, line, i);
  if (long !== null) {
    return long;
  }
  const ch = line[i] ?? "";
  if (language.tags === true && ch === "<") {
    const end = line.indexOf(">", i);
    return { kind: "tag", length: end < 0 ? line.length - i : end + 1 - i };
  }
  if (language.quotes.includes(ch)) {
    return { kind: "string", length: quoted(line, i) };
  }
  const word = at(identifier, line, i);
  if (word !== null) {
    return { kind: language.words.has(word) ? "keyword" : "", length: word.length };
  }
  const n = at(numeral, line, i);
  return n === null ? { kind: "", length: 1 } : { kind: "number", length: n.length };
}

type Colored = { readonly runs: readonly Run[]; readonly open: Open };

/** colored splits one line, given what was left open before it. */
function colored(language: Language, line: string, before: Open): Colored {
  let open = before;
  const runs: { kind: Kind; text: string }[] = [];
  let i = 0;
  while (i < line.length) {
    const t: Token = open === null ? token(language, line, i) : closing(line, i, open);
    open = t.open === undefined ? open : t.open;
    const text = line.slice(i, i + t.length);
    const last = runs[runs.length - 1];
    if (last !== undefined && last.kind === t.kind) {
      last.text += text;
    } else {
      runs.push({ kind: t.kind, text });
    }
    i += t.length;
  }
  return { runs, open };
}

/** How many runs one call makes before the lines after are shown plain: each run of color is an element of the page. */
const mostRuns = 100_000;

/** highlight splits lines into runs. A comment or a long string left open carries to the next line. colors is how many runs may
 * still be made, shared by the calls given the same one. */
export function highlight(
  lines: readonly string[],
  name: string,
  colors: { left: number } = { left: mostRuns },
): readonly (readonly Run[])[] {
  const language = languages.get(name);
  let open: Open = null;
  return lines.map((line) => {
    if (language === undefined || line.length > longest || colors.left <= 0) {
      return [{ kind: "", text: line }];
    }
    const next = colored(language, line, open);
    open = next.open;
    colors.left -= next.runs.length;
    return next.runs;
  });
}
