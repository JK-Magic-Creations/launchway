import { lazy, Suspense } from "react";
import { part } from "../../app/lazyPart.tsx";
import { Loading } from "../../kit/Loading.tsx";

const Loaded = lazy(() => part(import("./Tokens.tsx")).then((m) => ({ default: m.Tokens })));

/** LazyTokens is the access tokens page, loaded when a person first opens it. */
export function LazyTokens() {
  return (
    <Suspense fallback={<Loading what="your access tokens" />}>
      <Loaded />
    </Suspense>
  );
}
