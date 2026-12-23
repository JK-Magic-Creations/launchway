import { lazy, Suspense } from "react";
import { part } from "../app/lazyPart.tsx";
import { Loading } from "../kit/Loading.tsx";
import type { EditorProps } from "./Editor.tsx";

const Loaded = lazy(() => part(import("./Editor.tsx")).then((m) => ({ default: m.Editor })));

/** The editor is loaded when a definition is opened, not with the page's runs. */
export function LazyEditor(props: EditorProps) {
  return (
    <Suspense fallback={<Loading what="the editor" />}>
      <Loaded {...props} />
    </Suspense>
  );
}
