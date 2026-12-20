import { useCallback, useId } from "react";
import { operatorCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useQuery } from "../../app/router.ts";
import { useKeyset } from "../../app/useKeyset.ts";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Link, navigate } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { type Choice, SelectField } from "../../kit/SelectField.tsx";
import { ShowMore } from "../../kit/ShowMore.tsx";
import { Time } from "../../kit/Time.tsx";
import { stateWords } from "./words.ts";

type Organization = Schemas["OrganizationInfo"];
type State = Organization["state"];
type Filter = State | "all";

const filters: readonly Choice<Filter>[] = [
  { value: "all", label: "Every state" },
  { value: "active", label: stateWords.active.label },
  { value: "suspended", label: stateWords.suspended.label },
  { value: "deleting", label: stateWords.deleting.label },
  { value: "deleted", label: stateWords.deleted.label },
];

/** The most Organizations a page of the list holds. */
const pageSize = 50;

/** organizationAddress is the address of an Organization's own page. */
export function organizationAddress(id: string): string {
  return `/operator/organizations/${encodeURIComponent(id)}`;
}

/** StatePill shows the state of an Organization in words and a tone. */
export function StatePill({ state }: { readonly state: State }) {
  const w = stateWords[state];
  return <Pill tone={w.tone}>{w.label}</Pill>;
}

function Row({ organization }: { readonly organization: Organization }) {
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="building" />
        <div className="row-main">
          <h3 className="row-title">
            <Link to={organizationAddress(organization.id)}>{organization.slug}</Link>
          </h3>
          <p className="row-meta">
            Created <Time at={organization.created_at} relative={true} />
          </p>
        </div>
        <div className="row-pills">
          <StatePill state={organization.state} />
        </div>
      </div>
      <details className="row-details">
        <summary>Details</summary>
        <dl className="details">
          <dt>Created</dt>
          <dd>
            <Time at={organization.created_at} />
          </dd>
          <dt>Organization id</dt>
          <dd>
            <code>{organization.id}</code>
          </dd>
        </dl>
      </details>
    </li>
  );
}

function List({ filter }: { readonly filter: Filter }) {
  const load = useCallback(
    async (after: string | undefined, signal: AbortSignal) => {
      const { data } = await operatorCall(
        "listOrganizations",
        {
          query: {
            ...(after === undefined ? {} : { after }),
            ...(filter === "all" ? {} : { state: filter }),
            limit: pageSize,
          },
        },
        signal,
      );
      return { items: data.items, next: data.next };
    },
    [filter],
  );
  const list = useKeyset(load);
  if (list.state === "loading") {
    return <Loading what="the Organizations" />;
  }
  if (list.state === "failed") {
    return <ErrorState error={list.error} />;
  }
  if (list.items.length === 0) {
    return filter === "all" ? (
      <EmptyState title="No Organization yet">
        Create the first one, then hand it to its first Owner with the invitation it comes with.
      </EmptyState>
    ) : (
      <EmptyState title="No Organization is in this state">Choose another state, or every state.</EmptyState>
    );
  }
  return (
    <>
      <ul className="rows">
        {list.items.map((o) => (
          <Row key={o.id} organization={o} />
        ))}
      </ul>
      <ShowMore
        shown={list.items.length}
        more={list.more}
        reading={list.reading}
        failed={list.failed}
        onMore={list.readMore}
      />
    </>
  );
}

/** Organizations lists the Organizations of the installation, a page at a time in the order they were made, with their state;
 * one state can be chosen. The operator sees each one's slug, state and times, never its name, members or content. */
export function Organizations() {
  // The state shown is in the address, so that Back from an Organization's page comes back to it.
  const asked = useQuery().get("state");
  const filter = filters.find((f) => f.value === asked)?.value ?? "all";
  const setFilter = (next: Filter) =>
    navigate(next === "all" ? "/operator/organizations" : `/operator/organizations?state=${next}`);
  const headingId = useId();
  return (
    <Page
      title="Organizations"
      lead="The Organizations of this installation, in the order they were made."
      help="You create Organizations, suspend and resume them, and delete them. You see each one's slug, state and times, never its name, its members or its content: those belong to its people. Every change you make is recorded in the installation's trail, and the Organization's own ledger says what changed it."
      actions={
        <Link to="/operator/organizations/new" className="button primary">
          <Icon name="plus" />
          <span>Create an Organization</span>
        </Link>
      }
    >
      <Focal>
        <section className="section" aria-labelledby={headingId}>
          <h2 id={headingId} className="visually-hidden">
            The Organizations
          </h2>
          <SelectField label="Show" value={filter} choices={filters} onChange={setFilter} />
          <List filter={filter} />
        </section>
      </Focal>
    </Page>
  );
}
