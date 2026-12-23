// A part of the application that is loaded when first shown, and what stands in its place when it does not arrive: after a release
// the files of the build a tab was opened with are gone. The rest of the page stays as it is, with what was typed into it.
import { useEffect, useState } from "react";
import { newerBuild, reloadFor } from "../api/newBuild.ts";
import { Button } from "../kit/Button.tsx";
import { unsaved } from "../kit/Link.tsx";

type Found = "asking" | "updated" | "network";

const words: Readonly<Record<Found, readonly [string, string]>> = {
  asking: ["Loading", "Part of the page did not arrive. Asking the server why."],
  updated: ["Launchway was updated", "This page is from the version before."],
  network: ["Part of the page did not load", "The network may have dropped, or the server did not answer."],
};

function MissingPart() {
  const [found, setFound] = useState<Found>("asking");
  useEffect(() => {
    let here = true;
    void newerBuild().then((entry) => {
      // With nothing to lose the new version is taken at once, at the address the person was going to.
      if (here && !(typeof entry === "string" && !unsaved() && reloadFor(entry))) {
        setFound(typeof entry === "string" ? "updated" : "network");
      }
    });
    return () => {
      here = false;
    };
  }, []);
  const [title, advice] = words[found];
  return (
    <div className="state error" role="alert">
      <h2>{title}</h2>
      <p>
        {advice}
        {found !== "asking" && unsaved() ? " What you typed is still here: copy it before you go on." : ""}
      </p>
      {found === "asking" ? null : (
        <Button onClick={() => window.location.reload()}>
          {found === "updated" ? "Load the new version" : "Try again"}
        </Button>
      )}
    </div>
  );
}

/** part waits for a part of the application that is loaded when first shown. When it does not arrive, every component asked of
 * it is one that says so, in its place. */
export function part<M extends object>(loading: Promise<M>): Promise<M> {
  // Not "then": a module that had it would be waited for in turn.
  return loading.catch(() => new Proxy({} as M, { get: (_, name) => (name === "then" ? undefined : MissingPart) }));
}
