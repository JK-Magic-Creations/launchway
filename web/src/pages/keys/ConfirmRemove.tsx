import { useState } from "react";
import { Button } from "../../kit/Button.tsx";

/** ConfirmRemove is a Remove button that asks first, naming what goes and saying what that means: a key, unless told otherwise. */
export function ConfirmRemove({
  name,
  busy,
  onRemove,
  verb = "Remove",
  detail = "It signs in no more, and it cannot be brought back: add the key again to use it.",
}: {
  readonly name: string;
  readonly busy: boolean;
  readonly onRemove: () => void;
  readonly verb?: string;
  readonly detail?: string;
}) {
  const [asking, setAsking] = useState(false);
  if (!asking) {
    return (
      <Button kind="danger" label={`${verb} ${name}`} onClick={() => setAsking(true)}>
        {verb}
      </Button>
    );
  }
  return (
    <fieldset className="confirm quiet">
      <legend>{`${verb} ${name}?`}</legend>
      <p>{detail}</p>
      <div className="actions">
        <Button
          kind="danger"
          onClick={() => {
            setAsking(false);
            onRemove();
          }}
          busy={busy}
        >
          {`${verb} ${name}`}
        </Button>
        <Button onClick={() => setAsking(false)}>Keep it</Button>
      </div>
    </fieldset>
  );
}
