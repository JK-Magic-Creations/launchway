import { useState } from "react";
import { Button } from "../../kit/Button.tsx";

/** ConfirmRemove is a Remove button that asks first, naming the key, because a removed key signs in no more and cannot be brought back. */
export function ConfirmRemove({
  name,
  busy,
  onRemove,
}: {
  readonly name: string;
  readonly busy: boolean;
  readonly onRemove: () => void;
}) {
  const [asking, setAsking] = useState(false);
  if (!asking) {
    return (
      <Button kind="danger" label={`Remove ${name}`} onClick={() => setAsking(true)}>
        Remove
      </Button>
    );
  }
  return (
    <fieldset className="confirm quiet">
      <legend>{`Remove ${name}?`}</legend>
      <p>It signs in no more, and it cannot be brought back: add the key again to use it.</p>
      <div className="actions">
        <Button
          kind="danger"
          onClick={() => {
            setAsking(false);
            onRemove();
          }}
          busy={busy}
        >
          {`Remove ${name}`}
        </Button>
        <Button onClick={() => setAsking(false)}>Keep it</Button>
      </div>
    </fieldset>
  );
}
