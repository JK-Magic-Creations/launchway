import { lazy, Suspense } from "react";
import { part } from "../../app/lazyPart.tsx";
import { Loading } from "../../kit/Loading.tsx";

const Loaded = lazy(() => part(import("./Delegate.tsx")).then((m) => ({ default: m.Delegate })));

/** LazyDelegate is the page that confirms a delegation, loaded when a person first opens it. */
export function LazyDelegate() {
  return (
    <Suspense fallback={<Loading what="the request" />}>
      <Loaded />
    </Suspense>
  );
}
