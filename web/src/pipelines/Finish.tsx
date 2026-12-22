import { useRef, useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { ApiError, settled } from "../api/http.ts";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Link, warnBeforeLeaving } from "../kit/Link.tsx";
import { viewAddress } from "../repositories/addresses.ts";
import { Name } from "../repositories/Name.tsx";
import { pipelineAddress } from "./addresses.ts";
import { CommitPanel, type Committed } from "./CommitForm.tsx";
import { Saved } from "./Saved.tsx";
import { serverSaving } from "./saving.ts";
import { shortCommit } from "./words.ts";

type Repository = Schemas["GitRepository"];

type Wanted = {
  readonly slug: string;
  readonly repository: Repository;
  readonly name: string;
  readonly path: string;
  /** The pool that runs it, named when there are several. */
  readonly pool?: string | undefined;
};

/** useCreate makes the pipeline, with one key for each pipeline intended, so that a press again after no answer makes no second one. */
function useCreate({ slug, repository, name, path, pool }: Wanted, address: string) {
  const key = useRef<{ readonly of: string; readonly key: string } | null>(null);
  return async (signal: AbortSignal) => {
    const of = `${name}\n${path}\n${pool ?? ""}`;
    if (key.current?.of !== of) {
      key.current = { of, key: crypto.randomUUID() };
    }
    try {
      await memberCall(
        "pipelinesCreatePipeline",
        {
          path: { organization: slug },
          headers: { ...csrf, "Idempotency-Key": key.current.key },
          body: {
            name,
            repository_url: address,
            repository_id: repository.id,
            definition_path: path,
            default_branch: repository.default_branch,
            ...(pool === undefined ? {} : { pool_id: pool }),
          },
        },
        signal,
      );
    } catch (err) {
      if (settled(err)) {
        key.current = null;
      }
      throw err;
    }
  };
}

const nameTaken = {
  title: "Another pipeline has this name",
  advice: "Type another name above, then create the pipeline. The file that is committed is used as it is.",
};

function NotMade({ error }: { readonly error: unknown }) {
  return error instanceof ApiError && error.kind === "forbidden" ? (
    <ErrorState
      error={error}
      wording={{
        title: "Your role does not let you make a pipeline",
        advice: "Making a pipeline needs the pipelines.create permission. Ask an Owner to give you a role that has it.",
      }}
    />
  ) : (
    <Failure error={error} wording={{ already_exists: nameTaken }} />
  );
}

/** Where the file is once the first half is done: a commit this page made, or a file the repository held already. */
type FileThere = { readonly path: string; readonly committed: Committed | null };

/** The command that does the second half, or both, where the page cannot. */
function commandOf({ repository, name, path }: Wanted): string {
  return [
    "launchway pipelines create-pipeline",
    `--name ${name}`,
    "--repository-url <clone address of the repository>",
    `--repository-id ${repository.id}`,
    `--definition-path ${path}`,
    `--default-branch ${repository.default_branch}`,
  ].join(" \\\n  ");
}

/** Done is what stands once the pipeline is made: the commit, the pull request, and why no run started. */
function Done({ wanted, there }: { readonly wanted: Wanted; readonly there: FileThere }) {
  const { repository, name } = wanted;
  const branch = repository.default_branch;
  const why = (
    <>
      <p>
        The pipeline <Name>{name}</Name> is made.
      </p>
      <p>
        {there.committed === null || there.committed.made.branch === branch
          ? "No run started: the pipeline did not exist when its file was committed. Start one from its page."
          : `No run started: the file is not on ${branch} yet. Once the pull request is merged, start a run from the pipeline's page.`}
      </p>
      <p className="panel-links">
        <Link to={pipelineAddress(name)}>Open the pipeline</Link>
      </p>
    </>
  );
  return there.committed === null ? (
    <Card title="Added">
      <div role="status">{why}</div>
    </Card>
  ) : (
    <Saved committed={there.committed} repository={repository.name} target={branch}>
      {why}
    </Saved>
  );
}

/** CreateOnly is the second half alone: offered when the file is in place and the pipeline is not made. */
function CreateOnly({
  wanted,
  there,
  busy,
  error,
  onCreate,
}: {
  readonly wanted: Wanted;
  readonly there: FileThere;
  readonly busy: boolean;
  readonly error: unknown;
  readonly onCreate: () => void;
}) {
  const { committed, path } = there;
  return (
    <>
      <p role="status">
        {committed === null ? (
          <>
            <code>{path}</code> is in the repository.
          </>
        ) : (
          <>
            Done: <code>{path}</code> is committed on <Name>{committed.made.branch}</Name> (
            <Link
              to={viewAddress(wanted.repository.name, {
                tab: "commits",
                ref: committed.made.branch,
                commit: committed.made.commit,
              })}
            >
              {shortCommit(committed.made.commit)}
            </Link>
            ).
          </>
        )}{" "}
        {error === null ? "" : "The pipeline is not made yet."}
      </p>
      {error === null ? null : <NotMade error={error} />}
      <div className="actions">
        <Button kind="primary" onClick={onCreate} busy={busy}>
          Create the pipeline
        </Button>
      </div>
    </>
  );
}

/** Finish commits the file and makes the pipeline that reads it, as one button. When the second half fails, what is done is said and
 * only the rest is offered. */
function Both({ wanted, address, text }: { readonly wanted: Wanted; readonly address: string; readonly text: string }) {
  const { slug, repository } = wanted;
  const saving = serverSaving(slug, repository.name);
  const [there, setThere] = useState<FileThere | null>(null);
  const [made, setMade] = useState(false);
  const action = useAction();
  // The path of a file that is there is kept, whatever name is typed afterwards.
  const create = useCreate({ ...wanted, path: there?.path ?? wanted.path }, address);
  const make = () =>
    void action.run(async (signal) => {
      await create(signal);
      warnBeforeLeaving(null);
      setMade(true);
    });
  // The first half is done: the second follows at once.
  const found = (committed: Committed | null) => {
    setThere({ path: wanted.path, committed });
    make();
  };
  if (there !== null && made) {
    return <Done wanted={wanted} there={there} />;
  }
  return (
    <Card title="Add it">
      {there === null ? (
        <CommitPanel
          saving={saving}
          branch={repository.default_branch}
          target={repository.default_branch}
          path={wanted.path}
          text={text}
          message={`${wanted.name}: add the pipeline`}
          proposed={`pipeline/${wanted.name}`}
          first="same"
          label="Commit the file and create the pipeline"
          read=""
          takeWords="Use the file that is there"
          busy={action.busy}
          onMade={found}
          onTake={() => found(null)}
        />
      ) : (
        <CreateOnly wanted={wanted} there={there} busy={action.busy} error={action.error} onCreate={make} />
      )}
    </Card>
  );
}

export function Finish({ text, ...wanted }: Wanted & { readonly text: string }) {
  const { repository, path } = wanted;
  const address = repository.clone_https ?? repository.clone_ssh;
  return address === undefined ? (
    <Card title="Two steps to finish">
      <p>
        The server does not say this repository's address, so the page cannot make the pipeline. Commit the file above
        to <strong>{repository.name}</strong> as <code>{path}</code>, then make the pipeline from a terminal:
      </p>
      <pre className="command">{commandOf(wanted)}</pre>
    </Card>
  ) : (
    <Both key={repository.id} wanted={wanted} address={address} text={text} />
  );
}
