import type { Wording } from "../../access/Failure.tsx";
import { operatorCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useQueryString } from "../../app/router.ts";
import { useRead } from "../../app/useRead.ts";
import { Focal, Page } from "../../kit/layout.tsx";
import type { FilterSpec } from "../trail/search.ts";
import { type Detail, type Kinds, pageSize, type Shown, type ShownPage, TrailView } from "../trail/TrailView.tsx";
import { installationActorWords } from "../trail/words.ts";

type Entry = Schemas["InstallationEntry"];
type Filter = "kind" | "organization" | "operator";

const filters: readonly FilterSpec<Filter>[] = [
  { name: "kind", label: "Kind", hint: "What happened, from the catalog of the installation's kinds.", takes: "kind" },
  { name: "organization", label: "Organization", hint: "The entries about one Organization, by its id.", takes: "id" },
  { name: "operator", label: "Operator", hint: "What one operator did, by the operator's id.", takes: "id" },
];

function shown(e: Entry): Shown {
  const details: Detail[] = [
    { label: "Actor", value: installationActorWords[e.actor.kind] },
    ...(e.actor.ref === undefined ? [] : [{ label: "Operator id", value: <code>{e.actor.ref}</code> }]),
    ...(e.organization === undefined ? [] : [{ label: "Organization id", value: <code>{e.organization}</code> }]),
    { label: "Cell", value: <code>{e.cell}</code> },
  ];
  return {
    id: e.id,
    kind: e.kind,
    recordedAt: e.recorded_at,
    time: e.time,
    outcome: null,
    who: `by ${installationActorWords[e.actor.kind]}`,
    facts: e.facts,
    sealed: null,
    sum: e.sum,
    details,
    narrow: [
      ...(e.actor.kind === "operator" && e.actor.ref !== undefined
        ? [{ filter: "operator", value: e.actor.ref, label: "Only what this operator did" }]
        : []),
      ...(e.organization === undefined
        ? []
        : [{ filter: "organization", value: e.organization, label: "Only the entries about this Organization" }]),
    ],
  };
}

const wording: Wording = {
  forbidden: {
    title: "This session cannot read the installation's trail",
    advice:
      "The server refused the read to this session. Every operator's session reads the installation's trail: sign in as the operator again, then try again.",
  },
};

async function load(
  q: Readonly<Record<string, string>>,
  cursor: string | undefined,
  signal: AbortSignal,
): Promise<ShownPage> {
  const { data } = await operatorCall(
    "listInstallationTrail",
    { query: { ...q, ...(cursor === undefined ? {} : { cursor }), limit: pageSize } },
    signal,
  );
  return {
    items: data.items.map(shown),
    next: data.next_cursor,
    settledBefore: data.settled_before,
    searchableFrom: data.searchable_from,
  };
}

async function loadKinds(signal: AbortSignal) {
  return (await operatorCall("listInstallationTrailKinds", {}, signal)).data;
}

/** Trail is the installation's own trail: the work done on the installation rather than inside an Organization, newest first. */
export function Trail() {
  const query = useQueryString();
  const read = useRead(loadKinds);
  const kinds: Kinds = read.state === "done" ? { state: "done", items: read.value.items } : { state: read.state };
  return (
    <Page
      title="Installation trail"
      lead="The work done on the installation itself, and who did it, newest first."
      help="The installation's trail records what is done to the installation rather than inside an Organization, such as creating, suspending and deleting Organizations, and every read of the trail itself. An entry is never changed or removed. What happens inside an Organization is in that Organization's own trail, which its members read. Thirteen months can be searched."
    >
      <Focal>
        <TrailView base="/operator/trail" filters={filters} kinds={kinds} query={query} load={load} wording={wording} />
      </Focal>
    </Page>
  );
}
