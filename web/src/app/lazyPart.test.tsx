import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { lazy, type ReactNode, Suspense } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { newBuildWaits, newerBuild, reloadFor, watchForNewBuild } from "../api/newBuild.ts";
import { navigate, unsaved, warnBeforeLeaving } from "../kit/Link.tsx";
import { part } from "./lazyPart.tsx";

const reload = vi.fn();
const assign = vi.fn();
const replace = vi.fn();
const page = (entry: string) => `<script type="module" crossorigin src="${entry}"></script>`;
const served = (entry: string) => vi.stubGlobal("fetch", () => Promise.resolve(new Response(page(entry))));

beforeEach(() => {
  reload.mockClear();
  assign.mockClear();
  replace.mockClear();
  window.sessionStorage.clear();
  vi.stubGlobal("location", { pathname: "/", search: "", reload, assign, replace });
  document.head.innerHTML = page("/assets/index-one.js");
});

type Module = { readonly Part: () => ReactNode };
const load = (module: () => Promise<Module>) => lazy(() => part(module()).then((m) => ({ default: m.Part })));
const Gone = load(() => Promise.reject(new TypeError("Failed to fetch dynamically imported module")));
function Shown() {
  return <p>here</p>;
}
const Here = load(() => Promise.resolve({ Part: Shown }));

/** A page with a box to write in and a part that is loaded when asked for. */
function show() {
  const tree = (part: boolean) => (
    <>
      <textarea aria-label="Note" />
      <Suspense fallback={<p>wait</p>}>{part ? <Gone /> : <Here />}</Suspense>
    </>
  );
  const view = render(tree(false));
  return () => view.rerender(tree(true));
}

describe("a part of the application that does not arrive", () => {
  it("loads the newer build by itself, once for each build", async () => {
    served("/assets/index-two.js");
    show()();
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
    document.body.innerHTML = "";
    show()();
    expect(await screen.findByRole("heading", { name: "Launchway was updated" })).toBeTruthy();
    expect(reload).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Load the new version" }));
    expect(reload).toHaveBeenCalledTimes(2);
  });

  it("keeps what was typed, and waits for the person", async () => {
    served("/assets/index-two.js");
    const lose = show();
    const box = await screen.findByLabelText<HTMLTextAreaElement>("Note");
    fireEvent.input(box, { target: { value: "half a thought" } });
    expect(unsaved()).toBe(true);
    lose();
    expect(await screen.findByText(/What you typed is still here/)).toBeTruthy();
    expect(box.value).toBe("half a thought");
    expect(reload).not.toHaveBeenCalled();
  });

  it("loads nothing by itself where it cannot remember that it did", () => {
    vi.spyOn(window.sessionStorage, "getItem").mockImplementation(() => {
      throw new Error("blocked");
    });
    expect(reloadFor("/assets/index-two.js")).toBe(false);
    expect(reload).not.toHaveBeenCalled();
  });

  it("says that the network failed when the build is the same, or cannot be asked", async () => {
    served("/assets/index-one.js");
    show()();
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    expect(reload).toHaveBeenCalledTimes(1);
    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("offline")));
    expect(await newerBuild()).toBeUndefined();
    vi.stubGlobal("fetch", () => Promise.resolve(new Response("", { status: 502 })));
    expect(await newerBuild()).toBeUndefined();
  });
});

describe("learning of a newer build before anything fails", () => {
  it("asks on focus, not too often, and takes the build at the next move", async () => {
    navigate("/first");
    expect(assign).not.toHaveBeenCalled();
    const now = vi.spyOn(Date, "now").mockReturnValue(1_000_000);
    const ask = vi.fn(() => Promise.resolve(new Response(page("/assets/index-two.js"))));
    vi.stubGlobal("fetch", ask);
    served("/assets/index-one.js");
    await newerBuild();
    vi.stubGlobal("fetch", ask);
    const stop = watchForNewBuild();
    act(() => {
      window.dispatchEvent(new Event("focus"));
    });
    expect(ask).not.toHaveBeenCalled();
    now.mockReturnValue(1_000_000 + 6 * 60_000);
    act(() => {
      window.dispatchEvent(new Event("focus"));
      window.dispatchEvent(new Event("focus"));
    });
    expect(ask).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(newBuildWaits()).toBe(true));
    stop();

    // A page that holds changes asks, and is left the ordinary way: the build is taken at the move after.
    warnBeforeLeaving("Lose it?");
    vi.stubGlobal("confirm", () => true);
    navigate("/second");
    expect(assign).not.toHaveBeenCalled();
    warnBeforeLeaving(null);
    navigate("/third");
    expect(assign).toHaveBeenCalledWith("/third");
    navigate("/fourth", true);
    expect(replace).toHaveBeenCalledWith("/fourth");
  });
});
