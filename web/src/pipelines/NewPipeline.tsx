import { useCallback, useMemo, useState } from "react";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useQuery } from "../app/router.ts";
import { useRead } from "../app/useRead.ts";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Cell, Grid, Page, Stack } from "../kit/layout.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { pipelinesAddress } from "./addresses.ts";
import { Finish } from "./Finish.tsx";
import { LazyEditor } from "./LazyEditor.tsx";
import { Refused } from "./Refused.tsx";
import { checkDefinition } from "./reads.ts";

const image = "registry.example.com/build/go:1.26";

/** The starting points: each is a file the server accepts once its image is one your Stations can fetch. */
export const templates = {
  command: {
    label: "Run one command",
    text: `on:
  push: {}
steps:
  - name: build
    image: ${image}
    run: make build
`,
  },
  checks: {
    label: "Lint and test together, then build",
    text: `on:
  push: {}
  pull_request: {}
defaults:
  image: ${image}
steps:
  # lint and test do not depend on each other
  - parallel:
      - name: lint
        run: make lint
      - name: test
        run: make test
  - name: build
    run: make build
`,
  },
  main: {
    label: "Test everywhere, publish from main",
    text: `on:
  push: {}
  pull_request: {}
defaults:
  image: ${image}
steps:
  - name: test
    run: make test
  - name: publish
    when: { if: "flight.branch == 'main'" }
    run: make publish
`,
  },
} as const;

type Template = keyof typeof templates;

/** A pipeline of its own file in the pipelines folder, named as the file: a repository may hold several. */
const pathOf = (name: string): string => `.launchway/pipelines/${name}.yaml`;
const namePattern = /^[a-z0-9][a-z0-9-]{0,62}$/;

/** A name a pipeline may have, made from a repository's name. */
const nameFrom = (repository: string): string =>
  repository
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, "-")
    .replace(/^-+/, "")
    .slice(0, 63);

/** Replace asks before another starting point takes the place of a text that was changed. */
function Replace({ onReplace, onKeep }: { readonly onReplace: () => void; readonly onKeep: () => void }) {
  return (
    <fieldset className="confirm quiet">
      <legend>Replace your text?</legend>
      <p>Starting from another one drops what you changed.</p>
      <div className="actions">
        <Button onClick={onReplace}>Replace it</Button>
        <Button onClick={onKeep}>Keep my text</Button>
      </div>
    </fieldset>
  );
}

/** useStart keeps the starting point and the text written from it: another starting point takes a changed text's place only when
 * the person says so. */
function useStart() {
  const [template, setTemplate] = useState<Template>("command");
  const [asked, setAsked] = useState<Template | null>(null);
  const [text, setText] = useState<string>(templates.command.text);
  const take = (next: Template) => {
    setTemplate(next);
    setText(templates[next].text);
    setAsked(null);
  };
  return {
    template,
    text,
    setText,
    asked,
    choose: (next: Template) => {
      if (text === templates[template].text) {
        take(next);
      } else {
        setAsked(next);
      }
    },
    replace: () => asked !== null && take(asked),
    keep: () => setAsked(null),
  };
}

type Pool = Schemas["StationPool"];

/** The pool that runs the pipeline. The server chooses it only when there is exactly one, so with several the person does. */
function usePool(pools: readonly Pool[]) {
  const [chosen, setChosen] = useState(pools[0]?.id ?? "");
  return { id: pools.length > 1 ? chosen : undefined, choose: setChosen };
}

function Writing({
  slug,
  repositories,
  pools,
}: {
  readonly slug: string;
  readonly repositories: readonly Schemas["GitRepository"][];
  readonly pools: readonly Pool[];
}) {
  const pool = usePool(pools);
  // A link from a repository names it, so that it is the one chosen.
  const asked = useQuery().get("repository");
  const [chosen, setChosen] = useState((repositories.find((r) => r.name === asked) ?? repositories[0])?.id ?? "");
  const start = useStart();
  const { template } = start;
  const [typed, setTyped] = useState<string | null>(null);
  const repository = repositories.find((r) => r.id === chosen) ?? (repositories[0] as Schemas["GitRepository"]);
  const name = typed ?? nameFrom(repository.name);
  const usable = namePattern.test(name);
  const known = usable ? name : "pipeline";
  const path = pathOf(known);
  const validate = useMemo(() => checkDefinition(slug, path, known), [slug, path, known]);
  return (
    <Stack>
      <Grid>
        <Cell span={4}>
          <SelectField
            label="Repository"
            value={repository.id}
            onChange={setChosen}
            choices={repositories.map((r) => ({ value: r.id, label: r.name }))}
          />
        </Cell>
        <Cell span={4}>
          <SelectField<Template>
            label="Start from"
            value={template}
            onChange={start.choose}
            choices={(Object.keys(templates) as Template[]).map((t) => ({ value: t, label: templates[t].label }))}
          />
        </Cell>
        <Cell span={4}>
          <TextField
            label="Pipeline name"
            value={name}
            onChange={setTyped}
            maxLength={63}
            {...(usable ? {} : { error: "Use lower-case letters, digits and hyphens." })}
          />
        </Cell>
        {pool.id === undefined ? null : (
          <Cell span={4}>
            <SelectField
              label="Runs on the pool"
              value={pool.id}
              onChange={pool.choose}
              choices={pools.map((p) => ({ value: p.id, label: p.name }))}
            />
          </Cell>
        )}
      </Grid>
      {start.asked === null ? null : <Replace onReplace={start.replace} onKeep={start.keep} />}
      <LazyEditor
        key={template}
        name={known}
        at={{ path, branch: repository.default_branch }}
        initial={templates[template].text}
        fallback={known}
        validate={validate}
        onText={start.setText}
      />
      {usable ? (
        <Finish slug={slug} repository={repository} name={name} path={path} text={start.text} pool={pool.id} />
      ) : null}
    </Stack>
  );
}

/** The repositories, and the pools of Stations. A person who may not list the pools leaves the choice to the server. */
async function choicesOf(slug: string, signal: AbortSignal) {
  const path = { organization: slug };
  const [repositories, pools] = await Promise.all([
    memberCall("gitListRepositories", { path, query: { limit: 100 } }, signal),
    memberCall("listStationPools", { path, query: { limit: 100 } }, signal).then(
      (answer) => answer.data.items,
      () => [],
    ),
  ]);
  return { repositories: repositories.data.items, pools };
}

function Loaded({ slug }: { readonly slug: string }) {
  const read = useRead(useCallback((signal: AbortSignal) => choicesOf(slug, signal), [slug]));
  if (read.state === "loading") {
    return <Loading what="the repositories" />;
  }
  if (read.state === "failed") {
    return <Refused error={read.error} what="The list of repositories" permission="git.read" action={null} />;
  }
  const live = read.value.repositories.filter((r) => !r.archived);
  return live.length === 0 ? (
    <EmptyState title="There is no repository yet">
      A pipeline is a file in a repository. <Link to="/repositories">Make a repository</Link> first.
    </EmptyState>
  ) : (
    <Writing slug={slug} repositories={live} pools={read.value.pools} />
  );
}

/** NewPipeline writes a new pipeline: a repository, a starting point, and the same editor as for one that exists. */
export function NewPipeline() {
  const slug = useOrganizationSlug();
  const may = useMayChange();
  if (slug === null) {
    return null;
  }
  return (
    <Page
      crumbs={[{ label: "Pipelines", to: pipelinesAddress }]}
      here="New pipeline"
      title="New pipeline"
      lead="A pipeline is a file in your repository. Write it here, then add it."
    >
      {may ? (
        <Loaded slug={slug} />
      ) : (
        <EmptyState title="You can read, not change">Ask an Owner for the right to make pipelines.</EmptyState>
      )}
    </Page>
  );
}
