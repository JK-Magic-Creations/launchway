import { useState } from "react";
import { Button } from "../../kit/Button.tsx";

/** ConfirmRevoke is the button that revokes a Station, which asks first and says what that means. */
export function ConfirmRevoke({
  station,
  busy,
  onRevoke,
}: {
  readonly station: string;
  readonly busy: boolean;
  readonly onRevoke: () => void;
}) {
  const [asking, setAsking] = useState(false);
  if (!asking) {
    return (
      <Button kind="remove" label={`Revoke Station ${station}`} onClick={() => setAsking(true)}>
        Revoke
      </Button>
    );
  }
  return (
    <fieldset className="confirm quiet">
      <legend>{`Revoke Station ${station}?`}</legend>
      <p>
        Every request it signs is refused at once, and the work it holds goes to another Station. It cannot be brought
        back: to use the machine again, join a new Station with a new join code.
      </p>
      <div className="actions">
        <Button
          kind="danger"
          onClick={() => {
            setAsking(false);
            onRevoke();
          }}
          busy={busy}
        >
          {`Revoke Station ${station}`}
        </Button>
        <Button onClick={() => setAsking(false)}>Keep it</Button>
      </div>
    </fieldset>
  );
}
