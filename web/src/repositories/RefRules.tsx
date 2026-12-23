import { useCallback, useState } from "react";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useAction } from "../app/useAction.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Pill } from "../kit/Pill.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { TextField } from "../kit/TextField.tsx";
import { Name } from "./Name.tsx";
import { Confirm, Refused } from "./settingsShared.tsx";
import { Failed } from "./shared.tsx";

type Rule = Schemas["GitRefRule"];
type Settings = Schemas["GitRefRuleSettings"];
type Kind = "heads" | "tags";

const allowances = [
  ["allow_direct", "People may push to it directly"],
  ["allow_force", "It may be forced"],
  ["allow_delete", "It may be deleted"],
  ["allow_create", "It may be created"],
] as const;

type Allowed = Pick<Settings, (typeof allowances)[number][0]>;

/** A new rule protects: nothing is allowed on what it covers until a box is ticked, except making it. */
const strict: Allowed = { allow_direct: false, allow_force: false, allow_delete: false, allow_create: true };

/** says is what a rule allows, in words. */
function says(rule: Rule): string {
  const no = [
    rule.allow_direct ? null : "no direct push",
    rule.allow_force ? null : "no force push",
    rule.allow_delete ? null : "no delete",
    rule.allow_create ? null : "no create",
  ].filter((s) => s !== null);
  const words = no.length === 0 ? "allows everything" : no.join(", ");
  return rule.bypass.length === 0 ? words : `${words}; ${rule.bypass.length} may bypass (${rule.bypass_reason ?? ""})`;
}

function Form({
  slug,
  repository,
  rule,
  onDone,
  onCancel,
}: {
  readonly slug: string;
  readonly repository: string;
  readonly rule: Rule | null;
  readonly onDone: (words: string) => void;
  readonly onCancel?: () => void;
}) {
  const [kind, setKind] = useState<Kind>("heads");
  const [name, setName] = useState("");
  const [allowed, setAllowed] = useState<Allowed>(rule ?? strict);
  const action = useAction();
  const pattern = rule === null ? `refs/${kind}/${name.trim()}` : rule.pattern;
  const save = () =>
    void action.run(async (signal) => {
      const body: Settings = {
        pattern,
        allow_direct: allowed.allow_direct,
        allow_force: allowed.allow_force,
        allow_delete: allowed.allow_delete,
        allow_create: allowed.allow_create,
        // Who may bypass is kept as it is: the server has no list of people's names to choose from here.
        creators: rule?.creators ?? [],
        bypass: rule?.bypass ?? [],
        bypass_reason: rule?.bypass_reason ?? "",
      };
      if (rule === null) {
        await memberCall("gitCreateRefRule", { path: { organization: slug, repository }, headers: csrf, body }, signal);
        setName("");
      } else {
        await memberCall(
          "gitUpdateRefRule",
          { path: { organization: slug, repository, rule: rule.id }, headers: csrf, body },
          signal,
        );
      }
      onDone(`The rule for ${pattern} was saved.`);
    });
  return (
    <fieldset className="confirm quiet">
      <legend>{rule === null ? "Protect branches or tags" : `Change the rule for ${rule.pattern}`}</legend>
      {rule === null ? (
        <>
          <SelectField<Kind>
            label="Which"
            value={kind}
            onChange={setKind}
            choices={[
              { value: "heads", label: "Branches" },
              { value: "tags", label: "Tags" },
            ]}
          />
          <TextField
            label="Name or pattern"
            hint="Such as main, release/** or v*. A star stands for anything inside one part of a name, two for any parts."
            value={name}
            onChange={setName}
            maxLength={200}
          />
        </>
      ) : null}
      {allowances.map(([key, words]) => (
        <p key={key}>
          <label>
            <input
              type="checkbox"
              checked={allowed[key]}
              onChange={(e) => setAllowed({ ...allowed, [key]: e.target.checked })}
            />{" "}
            {words}
          </label>
        </p>
      ))}
      <p className="hint">You are asked for your passkey first.</p>
      <div className="actions">
        <Button onClick={save} busy={action.busy} disabled={rule === null && name.trim() === ""}>
          {rule === null ? "Add the rule" : "Save the rule"}
        </Button>
        {onCancel === undefined ? null : <Button onClick={onCancel}>Cancel</Button>}
      </div>
      <Refused error={action.error} />
    </fieldset>
  );
}

function Row({
  slug,
  repository,
  rule,
  onDone,
}: {
  readonly slug: string;
  readonly repository: string;
  readonly rule: Rule;
  readonly onDone: (words: string) => void;
}) {
  const [open, setOpen] = useState<"edit" | "remove" | null>(null);
  const action = useAction();
  const remove = () =>
    void action.run(async (signal) => {
      await memberCall(
        "gitDeleteRefRule",
        { path: { organization: slug, repository, rule: rule.id }, headers: csrf },
        signal,
      );
      onDone(`The rule for ${rule.pattern} was removed.`);
    });
  const own = rule.scope === "repository";
  return (
    <li className="key-row">
      <div className="key-main">
        <strong>
          <code>
            <Name>{rule.pattern}</Name>
          </code>{" "}
          {rule.default ? <Pill>default</Pill> : null}
          {own ? null : <Pill tone="info">Organization</Pill>}
        </strong>
        <span className="branch-line">{says(rule)}</span>
      </div>
      {own ? (
        <>
          <Button label={`Change the rule for ${rule.pattern}`} onClick={() => setOpen("edit")}>
            Change
          </Button>
          <Button kind="danger" label={`Remove the rule for ${rule.pattern}`} onClick={() => setOpen("remove")}>
            Remove
          </Button>
        </>
      ) : null}
      {open === "edit" ? (
        <Form slug={slug} repository={repository} rule={rule} onDone={onDone} onCancel={() => setOpen(null)} />
      ) : null}
      {open === "remove" ? (
        <Confirm
          question={`Remove the rule for ${rule.pattern}?`}
          yes="Remove the rule"
          busy={action.busy}
          onYes={remove}
          onNo={() => setOpen(null)}
        >
          <p>What it forbids is then allowed, unless another rule forbids it. You are asked for your passkey first.</p>
        </Confirm>
      ) : null}
      <Refused error={action.error} />
    </li>
  );
}

function List({
  slug,
  repository,
  onDone,
}: {
  readonly slug: string;
  readonly repository: string;
  readonly onDone: (words: string) => void;
}) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "gitListRefRules",
        {
          path: { organization: slug, repository },
          query: { ...(cursor === undefined ? {} : { cursor }), limit: 50 },
        },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    [slug, repository],
  );
  const read = useKeyset(load);
  if (read.state === "loading") {
    return <Loading what="the rules" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The rules" />;
  }
  return (
    <>
      {read.items.length === 0 ? (
        <p>No rule: anyone who may push can force, delete and push anywhere.</p>
      ) : (
        <ul className="key-list" aria-label="Rules of branches and tags">
          {read.items.map((r) => (
            <Row key={r.id} slug={slug} repository={repository} rule={r} onDone={onDone} />
          ))}
        </ul>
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

/** RefRules lists what protects the branches and tags of a repository, and adds, changes and removes its own rules. */
export function RefRules({
  slug,
  repository,
  round,
  onDone,
}: {
  readonly slug: string;
  readonly repository: string;
  readonly round: number;
  readonly onDone: (words: string) => void;
}) {
  return (
    <Card title="Protected branches and tags">
      <List key={round} slug={slug} repository={repository} onDone={onDone} />
      <Form key={`new-${round}`} slug={slug} repository={repository} rule={null} onDone={onDone} />
    </Card>
  );
}
