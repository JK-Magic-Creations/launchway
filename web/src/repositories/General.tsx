import { useState } from "react";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { navigate } from "../kit/Link.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { repositoriesAddress, viewAddress } from "./addresses.ts";
import { Confirm, Refused } from "./settingsShared.tsx";

/** What a change of the repository needs: which one, the version read, and what to do once it is changed. */
type Change = {
  readonly slug: string;
  readonly repository: Schemas["GitRepository"];
  readonly etag: string;
  readonly onChanged: (words: string) => void;
};

type Visibility = Schemas["GitRepository"]["visibility"];

/** What a repository's name may hold, as the contract says it. */
const nameRule = /^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/;

export function General({ slug, repository, etag, onChanged }: Change) {
  const [name, setName] = useState(repository.name);
  const [branch, setBranch] = useState(repository.default_branch);
  const action = useAction();
  const renamed = name !== repository.name;
  const rebranched = branch.trim() !== repository.default_branch;
  const save = () =>
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "gitUpdateRepository",
        {
          path: { organization: slug, repository: repository.name },
          headers: { ...csrf, "If-Match": etag },
          body: {
            ...(renamed ? { name } : {}),
            ...(rebranched ? { default_branch: branch.trim() } : {}),
          },
        },
        signal,
      );
      if (renamed) {
        navigate(viewAddress(data.name, { tab: "settings" }));
      } else {
        onChanged("The default branch was changed.");
      }
    });
  return (
    <Card title="Name and default branch" focal={true}>
      <TextField
        label="Name"
        hint="The last part of the clone address. The old name keeps leading readers here until it is released."
        value={name}
        onChange={setName}
        maxLength={100}
        {...(nameRule.test(name) ? {} : { error: "Start with a letter or a digit, and use no spaces or other marks." })}
      />
      <TextField
        label="Default branch"
        hint="The branch a clone checks out, and the one the pages open."
        value={branch}
        onChange={setBranch}
        maxLength={200}
      />
      <div className="actions">
        <Button
          kind="primary"
          onClick={save}
          busy={action.busy}
          disabled={!(renamed || rebranched) || !nameRule.test(name) || branch.trim() === ""}
        >
          Save changes
        </Button>
      </div>
      <Refused error={action.error} />
    </Card>
  );
}

/** OldName releases a name the repository had, so that nothing is led from it any more and another may take it. */
export function OldName({ slug, repository, etag, onChanged }: Change) {
  const [name, setName] = useState("");
  const action = useAction();
  const release = () =>
    void action.run(async (signal) => {
      await memberCall(
        "gitReleaseOldName",
        {
          path: { organization: slug, repository: repository.name },
          headers: { ...csrf, "If-Match": etag },
          body: { name: name.trim() },
        },
        signal,
      );
      setName("");
      onChanged(`${name.trim()} was released.`);
    });
  return (
    <Card title="Release an old name">
      <TextField
        label="Old name"
        hint="A name this repository had. Once released, its address leads nowhere and another repository may take it."
        value={name}
        onChange={setName}
        maxLength={100}
      />
      <div className="actions">
        <Button onClick={release} busy={action.busy} disabled={name.trim() === ""}>
          Release the name
        </Button>
      </div>
      <Refused error={action.error} />
    </Card>
  );
}

const seenBy: Readonly<Record<Visibility, string>> = {
  private: "Only people whose role allows it read it.",
  internal: "Only people whose role allows it read it.",
  public: "Anyone who can reach this installation can fetch the code without signing in.",
};

export function VisibilityCard({ slug, repository, etag, onChanged }: Change) {
  const [visibility, setVisibility] = useState<Visibility>(repository.visibility);
  const [asking, setAsking] = useState(false);
  const action = useAction();
  const set = () =>
    void action.run(async (signal) => {
      setAsking(false);
      await memberCall(
        "gitSetRepositoryVisibility",
        {
          path: { organization: slug, repository: repository.name },
          headers: { ...csrf, "If-Match": etag },
          body: { visibility },
        },
        signal,
      );
      onChanged(`It is now ${visibility}.`);
    });
  return (
    <Card title="Who may read it">
      <SelectField<Visibility>
        label="Visibility"
        value={visibility}
        onChange={(v) => {
          setVisibility(v);
          setAsking(false);
        }}
        choices={[
          { value: "private", label: "Private" },
          { value: "internal", label: "Internal" },
          { value: "public", label: "Public" },
        ]}
        hint={seenBy[visibility]}
      />
      {asking ? (
        <Confirm
          question={`Make ${repository.name} public?`}
          yes="Make it public"
          busy={action.busy}
          onYes={set}
          onNo={() => setAsking(false)}
        >
          <p>
            All of its code and history can then be fetched by anyone, and what has been fetched cannot be taken back.
          </p>
        </Confirm>
      ) : (
        <div className="actions">
          <Button
            onClick={() => (visibility === "public" ? setAsking(true) : set())}
            busy={action.busy}
            disabled={visibility === repository.visibility}
          >
            Change visibility
          </Button>
        </div>
      )}
      <Refused error={action.error} />
    </Card>
  );
}

export function Archive({ slug, repository, etag, onChanged }: Change) {
  const action = useAction();
  const archived = !repository.archived;
  const set = () =>
    void action.run(async (signal) => {
      await memberCall(
        "gitUpdateRepository",
        {
          path: { organization: slug, repository: repository.name },
          headers: { ...csrf, "If-Match": etag },
          body: { archived },
        },
        signal,
      );
      onChanged(archived ? "It is archived." : "It is no longer archived.");
    });
  return (
    <Card title="Archive">
      <p>
        {repository.archived
          ? "This repository is archived."
          : "An archived repository is kept and read, and marked as no longer worked on."}
      </p>
      <div className="actions">
        <Button onClick={set} busy={action.busy}>
          {repository.archived ? "Unarchive it" : "Archive it"}
        </Button>
      </div>
      <Refused error={action.error} />
    </Card>
  );
}

export function ToTrash({ slug, repository, etag }: Change) {
  const [asking, setAsking] = useState(false);
  const [typed, setTyped] = useState("");
  const action = useAction();
  const remove = () =>
    void action.run(async (signal) => {
      await memberCall(
        "gitDeleteRepository",
        { path: { organization: slug, repository: repository.name }, headers: { ...csrf, "If-Match": etag } },
        signal,
      );
      navigate(repositoriesAddress);
    });
  return (
    <Card title="Move to the trash">
      <p>Its address is free at once. It can be brought back from the trash until it is removed there for good.</p>
      {asking ? (
        <Confirm
          question={`Move ${repository.name} to the trash?`}
          yes="Move to the trash"
          busy={action.busy}
          disabled={typed !== repository.name}
          onYes={remove}
          onNo={() => setAsking(false)}
        >
          <TextField label={`Type ${repository.name} to confirm`} value={typed} onChange={setTyped} maxLength={100} />
        </Confirm>
      ) : (
        <div className="actions">
          <Button kind="danger" onClick={() => setAsking(true)}>
            Move to the trash
          </Button>
        </div>
      )}
      <Refused error={action.error} />
    </Card>
  );
}
