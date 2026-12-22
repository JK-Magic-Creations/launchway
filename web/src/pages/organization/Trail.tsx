import { useCallback } from "react";
import type { Wording } from "../../access/Failure.tsx";
import { memberSession, trailAddress } from "../../access/memberSession.ts";
import { memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useParam, useQueryString } from "../../app/router.ts";
import { useRead } from "../../app/useRead.ts";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { Link } from "../../kit/Link.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import type { FilterSpec } from "../trail/search.ts";
import { type Detail, type Kinds, pageSize, type Shown, type ShownPage, TrailView } from "../trail/TrailView.tsx";
import { actorWords } from "../trail/words.ts";

type Entry = Schemas["AuditEntry"];
type Filter = "kind" | "actor" | "target" | "request";

const filters: readonly FilterSpec<Filter>[] = [
  { name: "kind", label: "Kind", hint: "What happened, from the catalog of kinds.", takes: "kind" },
  {
    name: "actor",
    label: "Actor",
    hint: "Who acted: the id of a person, a service, a Station or an agent.",
    takes: "id",
  },
  { name: "target", label: "Target", hint: "What the entry is about: the id of the thing.", takes: "id" },
  {
    name: "request",
    label: "Request",
    hint: "What one request wrote: the request id its answer carried, or a job's id.",
    takes: "id",
  },
];

function shown(e: Entry): Shown {
  const details: Detail[] = [
    { label: "Actor", value: `${actorWords[e.actor.kind]}, through ${e.actor.via}` },
    ...(e.actor.ref === undefined ? [] : [{ label: "Actor id", value: <code>{e.actor.ref}</code> }]),
    ...(e.actor.on_behalf_of === undefined
      ? []
      : [{ label: "On behalf of", value: <code>{e.actor.on_behalf_of}</code> }]),
    ...(e.actor.token === undefined ? [] : [{ label: "Credential id", value: <code>{e.actor.token}</code> }]),
    { label: "Target", value: <code>{e.target.kind}</code> },
    { label: "Target id", value: <code>{e.target.id}</code> },
    ...(e.operation === undefined ? [] : [{ label: "Operation", value: <code>{e.operation}</code> }]),
    ...(e.request === undefined ? [] : [{ label: "Request id", value: <code>{e.request}</code> }]),
  ];
  return {
    id: e.id,
    kind: e.kind,
    recordedAt: e.recorded_at,
    time: e.time,
    outcome: e.outcome,
    who: `by ${actorWords[e.actor.kind]}`,
    facts: e.facts,
    sealed: e.has_private,
    sum: e.sum,
    details,
    narrow: [
      ...(e.actor.ref === undefined
        ? []
        : [{ filter: "actor", value: e.actor.ref, label: "Only what this actor did" }]),
      { filter: "target", value: e.target.id, label: "Only the entries about this target" },
      ...(e.request === undefined
        ? []
        : [{ filter: "request", value: e.request, label: "Only what this request wrote" }]),
    ],
  };
}

const notOpen: Wording = {
  not_found: {
    title: "The trail of this Organization is not open to you",
    advice:
      "Reading the trail needs the right to read it, which an Owner holds. Or you are signed in to another Organization, or the slug is not right: the server answers all three the same way, so that it never says which Organizations exist.",
  },
};

const notYourRole: Wording = {
  not_found: {
    title: "Your role does not read the trail",
    advice:
      "You are a Viewer, and reading an Organization's trail needs the right to read it, which an Owner holds and a Viewer does not. An Owner can give you that role.",
  },
};

/** Trail is the audit trail of the Organization the person is signed in to: every change, and every read of it, newest first. */
export function Trail() {
  const asked = useParam("slug");
  const session = memberSession.useSession();
  // The session's Organization is the one every request is for; an address that names another is not shown.
  const slug = session.state === "signed-in" ? session.me.organization.slug : asked;
  const query = useQueryString();
  const load = useCallback(
    async (
      q: Readonly<Record<string, string>>,
      cursor: string | undefined,
      signal: AbortSignal,
    ): Promise<ShownPage> => {
      const { data } = await memberCall(
        "listAuditTrail",
        { path: { organization: slug }, query: { ...q, ...(cursor === undefined ? {} : { cursor }), limit: pageSize } },
        signal,
      );
      return {
        items: data.items.map(shown),
        next: data.next_cursor,
        settledBefore: data.settled_before,
        searchableFrom: data.searchable_from,
      };
    },
    [slug],
  );
  // A page whose address names another Organization reads nothing.
  const loadKinds = useCallback(
    async (signal: AbortSignal) =>
      asked === slug
        ? (await memberCall("listAuditKinds", { path: { organization: slug } }, signal)).data
        : { items: [] },
    [asked, slug],
  );
  const read = useRead(loadKinds);
  const kinds: Kinds = read.state === "done" ? { state: "done", items: read.value.items } : { state: read.state };
  // The frame draws this page only for a signed-in person.
  if (session.state !== "signed-in") {
    return null;
  }
  const viewer = session.me.role === "viewer";
  const lead = `What happened in ${session.me.organization.slug}, and who did it, newest first.`;
  const help =
    "The trail records every change made in the Organization and every read of the trail itself, with who did it, through which request, and when. An entry is never changed or removed. Thirteen months can be searched: this month and the twelve before it. Private fields, such as what an entry says about a person, are sealed apart from it and are not shown here.";
  return (
    <Page title="Audit trail" lead={lead} help={help}>
      <Focal>
        {asked !== slug ? (
          <EmptyState title="This is not your Organization">
            You are signed in to {session.me.organization.slug}.{" "}
            <Link to={trailAddress(slug)}>Open its audit trail</Link>.
          </EmptyState>
        ) : (
          <TrailView
            base={`/o/${slug}/trail`}
            filters={filters}
            kinds={kinds}
            query={query}
            load={load}
            // A Viewer's refusal is the role's: a Viewer reads no Organization's trail.
            wording={viewer ? notYourRole : notOpen}
          />
        )}
      </Focal>
    </Page>
  );
}
