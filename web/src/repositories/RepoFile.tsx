import type { Schemas } from "../api/contract.gen.ts";
import { Button } from "../kit/Button.tsx";
import { Link } from "../kit/Link.tsx";
import { Tabs } from "../kit/Tabs.tsx";
import { type FileMode, type RepositoryView, viewAddress } from "./addresses.ts";
import { Blame } from "./Blame.tsx";
import { CopyText } from "./Clone.tsx";
import { CodeLines } from "./CodeLines.tsx";
import { FileView } from "./FileView.tsx";
import { markedIn, useHash } from "./lineMarks.ts";
import { Markdown } from "./Markdown.tsx";
import type { CodeSource } from "./source.ts";

type Blob = Schemas["GitBlob"];

const modeWords = { preview: "Preview", code: "Code", blame: "Blame", raw: "Raw" } as const;

/** download gives the person the file as text, made in the page from what was read. */
function download(path: string, content: string): void {
  const url = URL.createObjectURL(new globalThis.Blob([content], { type: "text/plain;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = path.slice(path.lastIndexOf("/") + 1);
  a.click();
  URL.revokeObjectURL(url);
}

function Raw({ blob, content }: { readonly blob: Blob; readonly content: string }) {
  return (
    <>
      <div className="actions">
        <CopyText label="Copy the file's text" text={content} />
        {blob.truncated ? null : <Button onClick={() => download(blob.path, content)}>Download</Button>}
      </div>
      <section aria-label={`Raw text of ${blob.path}`} className="command raw-text">
        <code>{content}</code>
      </section>
    </>
  );
}

type Where = {
  readonly source: CodeSource;
  readonly repository: string;
  readonly view: RepositoryView;
};

function Shown({ blob, content, mode, where }: Props & { readonly content: string; readonly mode: FileMode }) {
  if (mode === "raw") {
    return <Raw blob={blob} content={content} />;
  }
  if (mode === "blame") {
    return <Blame source={where.source} repository={where.repository} at={blob.commit} path={blob.path} />;
  }
  if (mode === "preview") {
    const folder = blob.path.slice(0, Math.max(blob.path.lastIndexOf("/"), 0));
    const { ref } = where.view;
    return (
      <Markdown
        text={content}
        place={{ repository: where.repository, ...(ref === undefined ? {} : { ref }), folder, folders: new Set() }}
      />
    );
  }
  return <CodeLines path={blob.path} text={content} />;
}

type Props = { readonly blob: Blob; readonly where: Where };

/** Ways is the text of a file with the ways to show it: the rendered document for Markdown, the lines, who changed each, and the
 * text alone. */
function Ways({ blob, where, content }: Props & { readonly content: string }) {
  const hash = useHash();
  const markdown = /\.(md|markdown)$/i.test(blob.path);
  const modes: readonly FileMode[] = markdown ? ["preview", "code", "blame", "raw"] : ["code", "blame", "raw"];
  // A link to a line shows the lines.
  const own = markdown && markedIn(hash) === null ? "preview" : "code";
  const mode = where.view.as !== undefined && modes.includes(where.view.as) ? where.view.as : own;
  const { ref } = where.view;
  const at = (of: string | undefined, as: FileMode) =>
    viewAddress(where.repository, { ...(of === undefined ? {} : { ref: of }), file: blob.path, as });
  return (
    <>
      <Tabs
        label="How the file is shown"
        current={mode}
        tabs={modes.map((m) => ({ id: m, label: modeWords[m], to: at(ref, m) }))}
      />
      <Shown blob={blob} content={content} mode={mode} where={where} />
      <p>
        <Link to={`${at(blob.commit, mode)}${hash}`}>Link to this exact version</Link>
      </p>
    </>
  );
}

/** RepoFile shows a file of a repository. */
export function RepoFile({ blob, where }: Props) {
  return <FileView blob={blob} show={(content) => <Ways blob={blob} where={where} content={content} />} />;
}
