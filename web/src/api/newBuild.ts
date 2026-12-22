// Releases are frequent, and each one replaces the files of the one before. A tab learns that the server has a newer build by the
// entry file the server's page names, and takes it at its next move, or when a part of the old build is found gone.

const often = 5 * 60_000;
/** The entry file this tab runs. */
const running = () => document.querySelector('script[type="module"][src]')?.getAttribute("src") ?? null;

let waits = false;

/** newerBuild gives the entry file of a newer build than the one running, null when the server has the same one, and nothing when
 * it could not be asked. */
export async function newerBuild(): Promise<string | null | undefined> {
  const mine = running();
  try {
    const answer = await fetch("/", { cache: "no-store", headers: { Accept: "text/html" } });
    const entry = /<script\b[^>]*\bsrc="([^"]+\.js)"/.exec(answer.ok ? await answer.text() : "")?.[1];
    if (mine === null || entry === undefined) {
      return undefined;
    }
    waits = entry !== mine;
    return waits ? entry : null;
  } catch {
    return undefined;
  }
}

/** newBuildWaits says whether a newer build was seen: the next move loads it. */
export const newBuildWaits = (): boolean => waits;

/** reloadFor loads the page again for the build with this entry file, once: a second time for the same build would be a loop. */
export function reloadFor(entry: string): boolean {
  try {
    if (window.sessionStorage.getItem("launchway:reloaded") === entry) {
      return false;
    }
    window.sessionStorage.setItem("launchway:reloaded", entry);
  } catch {
    // Without a place to remember it, only the person loads the page again.
    return false;
  }
  window.location.reload();
  return true;
}

/** watchForNewBuild asks, when the tab gets the focus and no more than once in some minutes, whether there is a newer build. */
export function watchForNewBuild(): () => void {
  let asked = Date.now();
  const ask = () => {
    if (!waits && Date.now() - asked >= often) {
      asked = Date.now();
      void newerBuild();
    }
  };
  window.addEventListener("focus", ask);
  return () => window.removeEventListener("focus", ask);
}
