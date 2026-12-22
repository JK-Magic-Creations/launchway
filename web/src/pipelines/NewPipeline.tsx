import { useCallback, useMemo, useState } from "react";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { useMayChange } from "../app/viewer.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Cell, Grid, Page, Stack } from "../kit/layout.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { pipelinesAddress } from "./addresses.ts";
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

/** ByHand says the two steps that make the pipeline while the server cannot commit the file for the page. */
function ByHand({ repository, name }: { readonly repository: Schemas["GitRepository"]; readonly name: string }) {
  const path = pathOf(name);
  const address = repository.clone_https ?? "<clone address of the repository>";
  return (
    <Card title="Two steps to finish">
      <ol>
        <li>
          Commit the file above to <strong>{repository.name}</strong> on <strong>{repository.default_branch}</strong> as{" "}
          <code>{path}</code>.
        </li>
        <li>
          Make the pipeline, from a terminal:
          <pre className="command">
            {[
              "launchway pipelines create-pipeline",
              `--name ${name}`,
              `--repository-url ${address}`,
              `--repository-id ${repository.id}`,
              `--definition-path ${path}`,
              `--default-branch ${repository.default_branch}`,
            ].join(" \\\n  ")}
          </pre>
        </li>
      </ol>
    </Card>
  );
}

function Writing({
  slug,
  repositories,
}: {
  readonly slug: string;
  readonly repositories: readonly Schemas["GitRepository"][];
}) {
  const [chosen, setChosen] = useState(repositories[0]?.id ?? "");
  const [template, setTemplate] = useState<Template>("command");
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
            onChange={setTemplate}
            choices={(Object.keys(templates) as Template[]).map((t) => ({ value: t, label: templates[t].label }))}
            hint="Choosing another starts the text again."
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
      </Grid>
      <LazyEditor
        key={template}
        name={known}
        at={{ path, branch: repository.default_branch }}
        initial={templates[template].text}
        fallback={known}
        validate={validate}
      />
      {usable ? <ByHand repository={repository} name={name} /> : null}
    </Stack>
  );
}

function Loaded({ slug }: { readonly slug: string }) {
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) =>
        (await memberCall("gitListRepositories", { path: { organization: slug }, query: { limit: 100 } }, signal)).data
          .items,
      [slug],
    ),
  );
  if (read.state === "loading") {
    return <Loading what="the repositories" />;
  }
  if (read.state === "failed") {
    return <Refused error={read.error} what="The list of repositories" permission="git.read" action={null} />;
  }
  const live = read.value.filter((r) => !r.archived);
  return live.length === 0 ? (
    <EmptyState title="There is no repository yet">
      A pipeline is a file in a repository. <Link to="/repositories">Make a repository</Link> first.
    </EmptyState>
  ) : (
    <Writing slug={slug} repositories={live} />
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
