import { type FormEvent, useState } from "react";
import { Failure, type Wording } from "../access/Failure.tsx";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Dialog } from "../kit/Dialog.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Stack } from "../kit/layout.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { repositoryAddress } from "./addresses.ts";
import { readVersion } from "./version.ts";

type Visibility = Schemas["GitRepository"]["visibility"];

/** What a repository's name may hold, as the contract says it: a test of the server's rule, so that a name it would refuse is said
 * at the field before anything is sent. */
const nameRule = /^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/;

const wording: Wording = {
  already_exists: {
    title: "A repository already has this name",
    advice:
      "Choose another name. A name that a renamed repository had stays taken until it is released in that repository's settings.",
  },
  organization_suspended: {
    title: "The Organization is suspended",
    advice: "Nothing can be made until the operator of the installation lifts the suspension.",
  },
};

/** NewRepository asks what a repository is made with, makes it and opens its page, which says how to push to it. A repository is
 * made private by the server; another visibility is set right after, and if that is refused the dialog says the repository was made
 * and stayed private. */
export function NewRepository({ slug, onClose }: { readonly slug: string; readonly onClose: () => void }) {
  const [name, setName] = useState("");
  const [branch, setBranch] = useState("main");
  const [visibility, setVisibility] = useState<Visibility>("private");
  const [refused, setRefused] = useState(false);
  const [made, setMade] = useState<string | null>(null);
  const action = useAction();
  const create = (event: FormEvent) => {
    event.preventDefault();
    if (!nameRule.test(name)) {
      setRefused(true);
      return;
    }
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "gitCreateRepository",
        {
          path: { organization: slug },
          headers: csrf,
          body: { name, ...(branch.trim() === "" ? {} : { default_branch: branch.trim() }) },
        },
        signal,
      );
      if (visibility !== "private") {
        setMade(data.name);
        // The server takes a change of visibility only against the version read, and "any version" is not one.
        const { etag } = await readVersion(slug, data.name, signal);
        await memberCall(
          "gitSetRepositoryVisibility",
          {
            path: { organization: slug, repository: data.name },
            headers: { ...csrf, "If-Match": etag },
            body: { visibility },
          },
          signal,
        );
      }
      navigate(repositoryAddress(data.name));
    });
  };
  return (
    <Dialog title="New repository" onClose={onClose}>
      {made === null ? (
        <form onSubmit={create} noValidate={true}>
          <Stack>
            <TextField
              label="Name"
              value={name}
              onChange={(v) => {
                setName(v);
                setRefused(false);
              }}
              hint="Letters, digits, dot, dash and underscore. It is the last part of the clone address."
              maxLength={100}
              {...(refused ? { error: "Start with a letter or a digit, and use no spaces or other marks." } : {})}
            />
            <SelectField<Visibility>
              label="Visibility"
              value={visibility}
              onChange={setVisibility}
              choices={[
                { value: "private", label: "Private" },
                { value: "internal", label: "Internal" },
                { value: "public", label: "Public" },
              ]}
              hint="Public lets anyone fetch the code without signing in. Private and internal are read only by people whose role allows it."
            />
            <TextField
              label="Default branch"
              value={branch}
              onChange={setBranch}
              hint="main when left empty."
              maxLength={200}
            />
            {action.error === null ? null : <Failure error={action.error} wording={wording} />}
            <div className="actions">
              <Button kind="primary" submit={true} busy={action.busy}>
                Create repository
              </Button>
              <Button onClick={onClose}>Cancel</Button>
            </div>
          </Stack>
        </form>
      ) : (
        <Stack>
          {action.error === null ? (
            <p role="status">Setting who may read {made}…</p>
          ) : (
            <>
              <p>
                <strong>{made}</strong> was made, and it is private. Its visibility was not changed.
              </p>
              <Failure error={action.error} />
              <p>
                <Link to={repositoryAddress(made)}>Open {made}</Link>
              </p>
            </>
          )}
          <div className="actions">
            <Button onClick={onClose}>Close</Button>
          </div>
        </Stack>
      )}
    </Dialog>
  );
}
