import { useCallback, useEffect, useRef, useState } from "react";
import { Failure, type Wording } from "../access/Failure.tsx";
import type { Schemas } from "../api/contract.gen.ts";
import { useAction } from "../app/useAction.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { navigate, warnBeforeLeaving } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack, Toolbar } from "../kit/layout.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextAreaField } from "../kit/TextAreaField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { type RepositoryView, viewAddress } from "./addresses.ts";
import type { Pulls } from "./pulls.ts";
import { RefPicker } from "./RefPicker.tsx";
import type { CodeSource } from "./source.ts";

type Compared = Schemas["GitCompare"];

// A refusal to open one is not a change of something read, which is what a conflict usually means.
const refusedWording: Wording = {
  conflict: { title: "The pull request was not opened", advice: "What you wrote is kept here. The server says why:" },
};

const leave = "This pull request is not opened yet. Leave and lose what you wrote?";

/** One key names one request: the same words sent again open one pull request, and changed words are a new request. */
function useKey(body: unknown): string {
  const held = useRef<{ readonly of: string; readonly key: string } | null>(null);
  const of = JSON.stringify(body);
  if (held.current?.of !== of) {
    held.current = { of, key: crypto.randomUUID() };
  }
  return held.current.key;
}

/** The title filled in: the only commit's subject, or the branch's name. */
const titleOf = (head: string, c: Compared): string =>
  (c.commits.length === 1 ? (c.commits[0]?.subject ?? head) : head).slice(0, 256);

function Form({
  pulls,
  base,
  head,
  compared,
}: {
  readonly pulls: Pulls;
  readonly base: string;
  readonly head: string;
  readonly compared: Compared;
}) {
  const [typed, setTitle] = useState<string | null>(null);
  const [body, setBody] = useState("");
  const [as, setAs] = useState<"ready" | "draft">("ready");
  const title = typed ?? titleOf(head, compared);
  const wanted = {
    title: title.trim(),
    body,
    source_branch: head,
    target_branch: base,
    draft: as === "draft",
  };
  const key = useKey(wanted);
  const action = useAction();
  const written = typed !== null || body !== "";
  useEffect(() => {
    warnBeforeLeaving(written ? leave : null);
    return () => warnBeforeLeaving(null);
  }, [written]);
  const open = () =>
    action.run(async () => {
      const made = await pulls.open(wanted, key);
      warnBeforeLeaving(null);
      navigate(viewAddress(pulls.repository, { tab: "pulls", pull: String(made.number) }));
    });
  return (
    <Stack>
      <p className="muted">
        Commits to propose: {compared.ahead}. Changed files: {compared.files.length}.
      </p>
      <TextField label="Title" value={title} onChange={setTitle} maxLength={256} />
      <TextAreaField label="Description" hint="Markdown." value={body} onChange={setBody} rows={8} />
      <SelectField<"ready" | "draft">
        label="Open as"
        value={as}
        onChange={setAs}
        choices={[
          { value: "ready", label: "Ready for review" },
          { value: "draft", label: "Draft" },
        ]}
      />
      {action.error === null ? null : <Failure error={action.error} wording={refusedWording} />}
      <div className="actions">
        <Button kind="primary" onClick={() => void open()} busy={action.busy} disabled={wanted.title === ""}>
          Open pull request
        </Button>
      </div>
    </Stack>
  );
}

/** What the branch brings, read before anything is offered: a branch with nothing new has nothing to propose. */
function Between({
  pulls,
  source,
  base,
  head,
}: {
  readonly pulls: Pulls;
  readonly source: CodeSource;
  readonly base: string;
  readonly head: string;
}) {
  const read = useRead(
    useCallback((signal: AbortSignal) => source.compare({ base, head }, signal), [source, base, head]),
  );
  if (read.state === "loading") {
    return <Loading what="the comparison" />;
  }
  if (read.state === "failed") {
    return <Failure error={read.error} />;
  }
  if (read.value.ahead === 0) {
    return (
      <EmptyState title="There is nothing to propose">
        {head} has no commit that {base} lacks. Choose another branch.
      </EmptyState>
    );
  }
  return <Form pulls={pulls} base={base} head={head} compared={read.value} />;
}

/** PullNew opens a pull request: from which branch, into which, with what words. */
export function PullNew({
  pulls,
  source,
  view,
  defaultBranch,
}: {
  readonly pulls: Pulls;
  readonly source: CodeSource;
  readonly view: RepositoryView;
  readonly defaultBranch: string;
}) {
  const base = view.base ?? defaultBranch;
  const head = view.head ?? "";
  const to = (b: string, h: string) => viewAddress(pulls.repository, { tab: "pulls", act: "new", base: b, head: h });
  return (
    <Card title="New pull request" focal={true}>
      <Stack>
        <Toolbar>
          <span>From</span>
          <RefPicker
            source={source}
            what="From"
            current={head === "" ? "Choose a branch" : head}
            to={(ref) => to(base, ref)}
          />
          <span>into</span>
          <RefPicker source={source} what="Into" current={base} to={(ref) => to(ref, head)} />
        </Toolbar>
        {head === "" || head === base ? (
          <EmptyState title="Choose the branch with your changes">It must be another branch than {base}.</EmptyState>
        ) : (
          <Between key={`${base}\n${head}`} pulls={pulls} source={source} base={base} head={head} />
        )}
      </Stack>
    </Card>
  );
}
