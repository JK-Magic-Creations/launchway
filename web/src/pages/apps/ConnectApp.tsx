import { useCallback, useState } from "react";
import { appConfigApi } from "../../appConfigApi";
import { canOperate, useMe } from "../../auth";
import { ErrorBox } from "../../components/ui";
import { useLoad } from "../../guided/useLoad";
import { Button } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import type { AppCtx } from "./ctx";
import { LANGUAGES, snippet, type Language } from "./configModel";

/** "Connect your app": the application key for this environment and the code that points an OpenFeature SDK at Launchway, for each language. The key is shown once, when it is made; only a hash is kept. */
export function ConnectApp({ ctx, flag }: { ctx: AppCtx; flag: string }) {
  const me = useMe();
  const can = !!me?.admin || canOperate(me, ctx.repo);
  const [lang, setLang] = useState<Language>("Node");
  const [made, setMade] = useState<string>("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const keys = useLoad(useCallback(() => (can ? appConfigApi.keys(ctx.repo, ctx.service, ctx.environment) : Promise.resolve({ keys: [] })), [can, ctx.repo, ctx.service, ctx.environment]));
  const host = typeof window === "undefined" ? "https://launchway.example.com" : window.location.origin;
  const make = async (kind: "server" | "client") => {
    setBusy(true); setError(null);
    try { const r = await appConfigApi.makeKey(ctx.repo, ctx.service, { environment: ctx.environment, name: `${ctx.service} in ${ctx.environment}`, kind }); setMade(r.key); keys.reload(); } catch (e) { setError(e); }
    setBusy(false);
  };
  const active = (keys.data?.keys ?? []).filter((k) => !k.revoked_at);
  return (
    <section className="ap-connect" aria-label="Connect your app" data-testid="connect">
      <h3>Connect your app</h3>
      <p className="faint small">Any OpenFeature SDK reads these toggles, and the live settings (as flags named <span className="mono">config.NAME</span>), through the OFREP provider, with a key for {ctx.service} in {ctx.environment}. A server key is a secret and is refused a request from a web page; a client key is for a browser and sees only the toggles marked client-visible, never a setting. Or point flagd at <span className="mono">{host}/flagd/v1/flags</span> as an HTTP source with the key as its bearer token.</p>
      <div className="ap-actions">
        {can && <Button sm onClick={() => make("server")} disabled={busy}>Make a key for {ctx.environment}</Button>}
        {can && <Button sm onClick={() => make("client")} disabled={busy}>Make a client key for a web page</Button>}
        {active.length > 0 && <span className="faint small">{active.length} key{active.length === 1 ? "" : "s"} in use: {active.map((k) => k.prefix).join(", ")}</span>}
        {!can && <Chip>An operator makes the key</Chip>}
      </div>
      <ErrorBox error={error} />
      {made && <p className="callout callout-info" role="status">The key, shown once (only a hash is kept): <span className="mono" data-testid="new-key">{made}</span>. Put it where the application reads secrets, never in its source.</p>}
      <div role="group" aria-label="Language" className="ap-actions">
        {LANGUAGES.map((l) => <Button key={l} sm kind={lang === l ? "pri" : undefined} aria-pressed={lang === l} onClick={() => setLang(l)}>{l}</Button>)}
      </div>
      <p className="faint small">An example to adapt: the provider packages follow their own releases.</p>
      <pre className="ap-pre" aria-label={`Code for ${lang}`}>{snippet(lang, host, "", flag)}</pre>
    </section>
  );
}
