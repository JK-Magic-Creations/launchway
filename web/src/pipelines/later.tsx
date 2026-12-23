import { type ComponentProps, lazy, Suspense } from "react";
import { part } from "../app/lazyPart.tsx";
import { Loading } from "../kit/Loading.tsx";

// The parts of a pipeline's page that are not on the screen when it opens: its file, and the run a save started. Each is loaded
// when it is first shown, so that the piece the page opens with stays within its budget and the page makes no more requests.

const Definition = lazy(() => part(import("./DefinitionTab.tsx")).then((m) => ({ default: m.DefinitionTab })));
const Started = lazy(() => part(import("./RunStarted.tsx")).then((m) => ({ default: m.RunStarted })));

const Outside = lazy(() => part(import("./Elsewhere.tsx")).then((m) => ({ default: m.Elsewhere })));

export function LaterElsewhere(props: ComponentProps<typeof Outside>) {
  return (
    <Suspense fallback={<Loading what="the file" />}>
      <Outside {...props} />
    </Suspense>
  );
}

export function LaterDefinitionTab(props: ComponentProps<typeof Definition>) {
  return (
    <Suspense fallback={<Loading what="the file" />}>
      <Definition {...props} />
    </Suspense>
  );
}

export function LaterRunStarted(props: ComponentProps<typeof Started>) {
  return (
    <Suspense fallback={<Loading what="the run" />}>
      <Started {...props} />
    </Suspense>
  );
}
