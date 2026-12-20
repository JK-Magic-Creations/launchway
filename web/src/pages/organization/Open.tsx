import { type FormEvent, useState } from "react";
import { memberSession } from "../../access/memberSession.ts";
import { useQueryString } from "../../app/router.ts";
import { Button } from "../../kit/Button.tsx";
import { navigate } from "../../kit/Link.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { slugError } from "../slug.ts";
import { roleWords } from "./words.ts";

/** Open asks which Organization the person is signed in to, by its slug, when this page has not learned it: the server names the
 * Organization of a session by its id, and its pages by its slug. It then opens the page the address names (open=trail), or
 * the members. */
export function Open() {
  const session = memberSession.useSession();
  const page = new URLSearchParams(useQueryString()).get("open") === "trail" ? "trail" : "members";
  const [slug, setSlug] = useState("");
  const [checked, setChecked] = useState(false);
  const bad = slugError(slug);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if (bad === null) {
      navigate(`/o/${slug}/${page}`);
    }
  };
  // The frame draws this page only for a signed-in person.
  if (session.state !== "signed-in") {
    return null;
  }
  return (
    <Page
      title="Open your Organization"
      lead={`You are signed in to an Organization as its ${roleWords[session.me.role]}. Name it to open it.`}
      help="This browser learns the slug of your Organization when you sign in with it. When the page was opened another way, such as after accepting an invitation or loading the page again, it asks for the slug once."
    >
      <Focal>
        <form onSubmit={submit} noValidate={true}>
          <TextField
            label="Organization"
            hint="Its slug: the short name in its addresses, the one you sign in with."
            value={slug}
            onChange={(v) => setSlug(v.trim().toLowerCase())}
            maxLength={40}
            {...(checked && bad !== null ? { error: bad } : {})}
          />
          <div className="actions">
            <Button kind="primary" submit={true}>
              Open
            </Button>
          </div>
        </form>
      </Focal>
    </Page>
  );
}
