import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import type { ApiError } from "../api/http.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Pill } from "../kit/Pill.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { viewAddress } from "./addresses.ts";
import { hasHidden } from "./code.ts";
import { HiddenNote, Name } from "./Name.tsx";
import type { CodeSource } from "./source.ts";
import { useDebounced, useRefs } from "./useRefs.ts";

// What several pages of repositories show, in one file: a page that shows them loads one, not three (WD-71).

/** missingRef finds the ref in the server's refusal of a branch, a tag or a commit that is not there. */
const missingRef = /^there is no branch, tag or commit "(.+?)"/;

/** Failed says in plain words why a read of a repository did not come: a thing that is not there, a role that may not read, or the
 * server's own words for anything else. what names the thing, as in "This file". */
export function Failed({
  error,
  what,
  action,
  repository,
}: {
  readonly error: ApiError;
  readonly what: string;
  readonly action?: ReactNode;
  /** The repository read, so that a ref that is not there leads to the ones that are. */
  readonly repository?: string;
}) {
  const ref = error.kind === "not_found" ? missingRef.exec(error.detail ?? "")?.[1] : undefined;
  if (ref !== undefined) {
    return (
      <ErrorState
        error={error}
        wording={{
          title: `There is no branch, tag or commit “${ref}”`,
          advice: "It may have been renamed or deleted, or the address has a mistake.",
        }}
        {...(repository === undefined
          ? { ...(action === undefined ? {} : { action }) }
          : {
              action: (
                <p>
                  <Link to={viewAddress(repository)}>Open the default branch</Link>{" "}
                  <Link to={viewAddress(repository, { tab: "branches" })}>See all branches</Link>
                </p>
              ),
            })}
      />
    );
  }
  const wording =
    error.kind === "not_found"
      ? {
          title: `${what} was not found`,
          advice: "It is not there, or the name or the ref is wrong, or it is not one you may read.",
        }
      : error.kind === "forbidden"
        ? {
            title: "Your role does not let you read this",
            advice: "Reading code needs the git.read permission. Ask an Owner to give you a role that has it.",
          }
        : undefined;
  return (
    <ErrorState
      error={error}
      {...(action === undefined ? {} : { action })}
      {...(wording === undefined ? {} : { wording })}
    />
  );
}

/** CopyText is a button that copies a text to the clipboard and says whether it did. */
export function CopyText({ label, text }: { readonly label: string; readonly text: string }) {
  const [copied, setCopied] = useState<"yes" | "no" | null>(null);
  const copy = () => {
    // A browser that gives the page no clipboard, as on an address that is not secure, is a copy that failed.
    Promise.resolve()
      .then(() => navigator.clipboard.writeText(text))
      .then(
        () => setCopied("yes"),
        () => setCopied("no"),
      );
  };
  return (
    <>
      <Button kind="quiet" label={label} onClick={copy}>
        Copy
      </Button>
      <span role="status" className="muted">
        {copied === "yes" ? "Copied." : copied === "no" ? "Not copied: select the text and copy it." : ""}
      </span>
    </>
  );
}

function Address({ label, text }: { readonly label: string; readonly text: string }) {
  return (
    <div className="clone-line">
      <p className="clone-label">{label}</p>
      <code className="clone-address">{text}</code>
      <CopyText label={`Copy the ${label} address`} text={text} />
    </div>
  );
}

/** The addresses a repository is cloned from, as the server gives them: one it was not told of is not there. */
export type CloneAddresses = { readonly https: string | undefined; readonly ssh: string | undefined };

/** CloneCard gives the addresses to clone from, each with a button that copies it. */
export function CloneCard({ https, ssh }: CloneAddresses) {
  return (
    <Card title="Clone this repository">
      {https === undefined ? null : <Address label="HTTPS" text={https} />}
      {ssh === undefined ? null : <Address label="SSH" text={ssh} />}
      {https === undefined ? null : (
        <p className="hint">
          Over HTTPS, the password is an <Link to="/account/tokens">access token</Link>.
        </p>
      )}
      {https === undefined && ssh === undefined ? (
        <p>This installation has not been told the address of its Git. Ask its operator to set it.</p>
      ) : null}
    </Card>
  );
}

type Kind = "branch" | "tag";

function Choices({
  source,
  kind,
  q,
  to,
}: {
  readonly source: CodeSource;
  readonly kind: Kind;
  readonly q: string;
  readonly to: (ref: string) => string;
}) {
  const read = useRefs(source, kind, useDebounced(q));
  if (read.state === "loading") {
    return <Loading what={kind === "branch" ? "the branches" : "the tags"} />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what={kind === "branch" ? "The list of branches" : "The list of tags"} />;
  }
  const rows: ListRow[] = read.items.map((r) => ({
    id: r.name,
    title: (
      <code>
        <Name>{r.name}</Name>
      </code>
    ),
    to: to(r.name),
    ...(r.is_default ? { end: <Pill>default</Pill> } : {}),
  }));
  return (
    <>
      {hasHidden(...read.items.map((r) => r.name)) ? <HiddenNote what="name" /> : null}
      {rows.length === 0 ? (
        <EmptyState title={q === "" ? (kind === "branch" ? "No branches yet" : "No tags yet") : `No ${kind} matches`} />
      ) : (
        <RowList label={kind === "branch" ? "Branches to open" : "Tags to open"} rows={rows} />
      )}
      <ShowMore
        shown={read.items.length}
        more={read.more}
        reading={read.reading}
        failed={read.failed}
        onMore={read.readMore}
      />
    </>
  );
}

/** RefPicker chooses the branch or the tag to look at: the one now shown on a button, and, opened, the branches and the tags of the
 * repository to find by name and open. Each choice is a link, so it can be opened in another tab. Nothing is read until it is opened. */
export function RefPicker({
  source,
  current,
  to,
  what = "Branch or tag",
}: {
  readonly source: CodeSource;
  /** What the choice is for, as the button is named. */
  readonly what?: string;
  /** The ref shown now, as words. */
  readonly current: string;
  readonly to: (ref: string) => string;
}) {
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<Kind>("branch");
  const [q, setQ] = useState("");
  const panel = useId();
  const wrap = useRef<HTMLDivElement>(null);
  // Escape closes the panel and returns to the button that opened it, when the focus is in the picker; a click outside closes it too.
  useEffect(() => {
    if (!open) {
      return;
    }
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape" && wrap.current?.contains(document.activeElement) === true) {
        setOpen(false);
        wrap.current?.querySelector<HTMLElement>("button")?.focus();
      }
    };
    const outside = (e: Event) => {
      if (e.target instanceof Node && wrap.current?.contains(e.target) === false) {
        setOpen(false);
      }
    };
    // Choosing a ref is following a link: the panel closes (a link opened in another tab by a modified click leaves it open).
    const chosen = (e: MouseEvent) => {
      const plain = !(e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) && e.button === 0;
      if (plain && e.target instanceof Element && e.target.closest(".ref-panel a") !== null) {
        setOpen(false);
      }
    };
    document.addEventListener("keydown", close);
    document.addEventListener("pointerdown", outside);
    document.addEventListener("click", chosen);
    return () => {
      document.removeEventListener("keydown", close);
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("click", chosen);
    };
  }, [open]);
  return (
    <div className="ref-picker" ref={wrap}>
      <Button expanded={open} controls={panel} onClick={() => setOpen(!open)} label={`${what}: ${current}`}>
        <Name>{current}</Name>
      </Button>
      {open ? (
        <div id={panel} className="ref-panel">
          <FilterTabs<Kind>
            label="Branches or tags"
            value={kind}
            onChange={setKind}
            options={[
              { id: "branch", label: "Branches" },
              { id: "tag", label: "Tags" },
            ]}
          />
          <SearchField label={kind === "branch" ? "Find a branch" : "Find a tag"} value={q} onChange={setQ} />
          <Choices key={kind} source={source} kind={kind} q={q} to={to} />
        </div>
      ) : null}
    </div>
  );
}

/** isBranch says whether a ref names a branch: nothing can be committed to a tag or a commit. No ref is the default branch. */
export async function isBranch(source: CodeSource, ref: string | undefined, signal: AbortSignal): Promise<boolean> {
  if (ref === undefined) {
    return true;
  }
  const found = await source.refs({ kind: "branch", q: ref, limit: 100 }, undefined, signal);
  return found.items.some((r) => r.name === ref);
}

/** What a repository has to show: nothing, tags only, or branches, and whether its default branch is one of them. */
export type Standing =
  | { readonly kind: "empty" | "tags" | "branches" }
  | { readonly kind: "no_default"; readonly shown: string; readonly only: boolean };

export async function standingOf(source: CodeSource, defaultBranch: string, signal: AbortSignal): Promise<Standing> {
  const page = await source.refs({ kind: "branch", limit: 100 }, undefined, signal);
  const first = page.items[0];
  if (first === undefined) {
    const tags = await source.refs({ kind: "tag", limit: 1 }, undefined, signal);
    return { kind: tags.items.length > 0 ? "tags" : "empty" };
  }
  if (
    page.items.some((r) => r.is_default) ||
    (page.next !== undefined && (await isBranch(source, defaultBranch, signal)))
  ) {
    return { kind: "branches" };
  }
  // The branch with the newest commit is where the work was last.
  const newest = page.items
    .slice(1)
    .reduce((a, b) => (Date.parse(b.tip.authored_at) > Date.parse(a.tip.authored_at) ? b : a), first);
  return { kind: "no_default", shown: newest.name, only: page.items.length === 1 };
}
