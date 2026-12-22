import type { Schemas } from "../api/contract.gen.ts";
import { Button } from "../kit/Button.tsx";

/** ProviderChoices is a button for each provider, named as the Organization called it. */
export function ProviderChoices({
  providers,
  busy,
  onPick,
}: {
  readonly providers: readonly Pick<Schemas["SignInProvider"], "connection" | "name">[];
  readonly busy: boolean;
  readonly onPick: (connection: string) => void;
}) {
  return (
    <div className="actions">
      {providers.map((p) => (
        <Button key={p.connection} onClick={() => onPick(p.connection)} busy={busy}>
          {`Continue with ${p.name}`}
        </Button>
      ))}
    </div>
  );
}
