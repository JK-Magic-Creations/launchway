import { useRef, useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { ApiError, settled } from "../api/http.ts";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { navigate } from "../kit/Link.tsx";
import { pipelineAddress } from "./addresses.ts";

type Repository = Schemas["GitRepository"];

type Wanted = {
  readonly slug: string;
  readonly repository: Repository;
  readonly name: string;
  readonly path: string;
};

/** What the repository holds at the path: nothing yet, the text of the page, or another text. */
type Held = "missing" | "same" | "other";

async function lookFor({ slug, repository, path }: Wanted, text: string, signal: AbortSignal): Promise<Held> {
  try {
    const { data } = await memberCall(
      "gitGetBlob",
      {
        path: { organization: slug, repository: repository.name },
        query: { ref: repository.default_branch, path },
      },
      signal,
    );
    return data.content === text ? "same" : "other";
  } catch (err) {
    if (err instanceof ApiError && err.kind === "not_found") {
      return "missing";
    }
    throw err;
  }
}

/** useCreate makes the pipeline, with one key for each pipeline intended, so that a press again after no answer makes no second one. */
function useCreate({ slug, repository, name, path }: Wanted, address: string) {
  const key = useRef<string | null>(null);
  return async (signal: AbortSignal) => {
    key.current ??= crypto.randomUUID();
    try {
      await memberCall(
        "pipelinesCreatePipeline",
        {
          path: { organization: slug },
          headers: { ...csrf, "Idempotency-Key": key.current },
          body: {
            name,
            repository_url: address,
            repository_id: repository.id,
            definition_path: path,
            default_branch: repository.default_branch,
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
    navigate(pipelineAddress(name));
  };
}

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
    <Failure error={error} />
  );
}

/** Create looks for the file in the repository and, once it is there, makes the pipeline that reads it. */
function Create({
  wanted,
  address,
  text,
}: {
  readonly wanted: Wanted;
  readonly address: string;
  readonly text: string;
}) {
  const [held, setHeld] = useState<Held | null>(null);
  const action = useAction();
  const create = useCreate(wanted, address);
  const look = () => action.run(async (signal) => setHeld(await lookFor(wanted, text, signal)));
  const branch = wanted.repository.default_branch;
  return (
    <>
      <p role="status">
        {held === null ? "" : null}
        {held === "missing" ? `The file is not on ${branch} yet.` : null}
        {held === "same" ? "The file is in the repository." : null}
        {held === "other"
          ? "A file is there, and it differs from the text above. The pipeline follows the one in the repository."
          : null}
      </p>
      <p className="panel-links">
        <Button onClick={() => void look()} busy={action.busy}>
          Look for the file
        </Button>
        {held === "same" || held === "other" ? (
          <Button onClick={() => void action.run(create)} busy={action.busy}>
            Create the pipeline
          </Button>
        ) : null}
      </p>
      {action.error === null ? null : <NotMade error={action.error} />}
    </>
  );
}

/** Finish says the two steps that make the pipeline while the server cannot commit the file for the page: commit it, then make the
 * pipeline here, or from a terminal. */
export function Finish({ text, ...wanted }: Wanted & { readonly text: string }) {
  const { repository, name, path } = wanted;
  const address = repository.clone_https ?? repository.clone_ssh;
  const command = [
    "launchway pipelines create-pipeline",
    `--name ${name}`,
    `--repository-url ${address ?? "<clone address of the repository>"}`,
    `--repository-id ${repository.id}`,
    `--definition-path ${path}`,
    `--default-branch ${repository.default_branch}`,
  ].join(" \\\n  ");
  return (
    <Card title="Two steps to finish">
      <ol>
        <li>
          Commit the file above to <strong>{repository.name}</strong> on <strong>{repository.default_branch}</strong> as{" "}
          <code>{path}</code>.
        </li>
        <li>
          Make the pipeline.
          {address === undefined ? (
            <p className="muted">The server does not say this repository's address, so make it from a terminal:</p>
          ) : (
            <>
              <Create key={`${repository.id}/${name}`} wanted={wanted} address={address} text={text} />
              <p className="muted">Or from a terminal:</p>
            </>
          )}
          <pre className="command">{command}</pre>
        </li>
      </ol>
    </Card>
  );
}
