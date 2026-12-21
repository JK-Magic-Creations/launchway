import { act, cleanup, fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Params } from "../app/router.ts";
import { navigate } from "../kit/Link.tsx";
import { PipelinePage } from "./PipelinePage.tsx";
import { RunPage } from "./RunPage.tsx";
import { samplePipelines } from "./sample.ts";
import { useHistory } from "./useHistory.ts";

afterEach(() => {
  vi.unstubAllEnvs();
  cleanup();
});

function open(name: string, view: string) {
  vi.stubEnv("VITE_SAMPLE_DATA", "1");
  window.history.replaceState(null, "", `/pipelines/${name}?view=${view}`);
  return render(
    <Params value={{ pipeline: name }}>
      <PipelinePage />
    </Params>,
  );
}

const file = () => screen.getByLabelText("The file") as HTMLTextAreaElement;
const settle = () => act(() => new Promise((r) => setTimeout(r, 450)));

describe("the one history", () => {
  it("undoes and redoes, joins quick changes to the same thing, and starts again", () => {
    const { result } = renderHook(() => useHistory("a"));
    act(() => result.current.commit("b", "k"));
    act(() => result.current.commit("c", "k"));
    expect(result.current.text).toBe("c");
    act(() => result.current.undo());
    expect(result.current.text).toBe("a");
    expect(result.current.canUndo).toBe(false);
    act(() => result.current.undo());
    expect(result.current.text).toBe("a");
    act(() => result.current.redo());
    expect(result.current.text).toBe("c");
    act(() => result.current.redo());
    act(() => result.current.commit("c"));
    expect(result.current.canRedo).toBe(false);
    act(() => result.current.commit("d"));
    act(() => result.current.commit("e"));
    act(() => result.current.undo());
    expect(result.current.text).toBe("d");
    act(() => result.current.reset("z"));
    expect(result.current).toMatchObject({ text: "z", canUndo: false, canRedo: false });
  });
});

describe("the runway and the file, both editable", () => {
  it("shows the file next to the runway, and typing in it redraws the runway", async () => {
    open("catalog-build", "both");
    expect(await screen.findByRole("region", { name: /^Runway of/ })).toBeTruthy();
    fireEvent.change(file(), { target: { value: file().value.replace("name: lint", "name: vet") } });
    await settle();
    expect(screen.getByRole("button", { name: /^vet/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^lint/ })).toBeNull();
    expect(screen.getByRole("region", { name: "Unsaved changes" }).textContent).toContain("added");
  });

  it("keeps the last good runway and says where a file cannot be read", async () => {
    open("catalog-build", "both");
    await screen.findByRole("region", { name: /^Runway of/ });
    fireEvent.change(file(), { target: { value: "name: x\nsteps: [" } });
    await settle();
    expect(screen.getByRole("list", { name: "Problems in the file" }).textContent).toMatch(/Line \d+:/);
    expect(screen.getByRole("region", { name: /^Runway of/ })).toBeTruthy();
    expect((screen.getByRole("button", { name: "Commit…" }) as HTMLButtonElement).disabled).toBe(true);
    expect(document.querySelectorAll(".gutter-line.bad").length).toBeGreaterThan(0);
    fireEvent.change(file(), { target: { value: "name: x\nsteps:\n  - name: y\n    kind: run\n" } });
    await settle();
    expect(screen.queryByRole("list", { name: "Problems in the file" })).toBeNull();
    expect(screen.getByRole("button", { name: /^y/ })).toBeTruthy();
  });

  it("selects a step's lines when its marker is clicked, and a step when the cursor is in its lines", async () => {
    open("catalog-build", "both");
    fireEvent.click(await screen.findByRole("button", { name: /^build image/ }));
    expect(document.querySelectorAll(".code-line.sel").length).toBe(3);
    expect(screen.getByRole("region", { name: "Main options of build image" })).toBeTruthy();
    const at = file().value.indexOf("name: lint");
    file().setSelectionRange(at, at);
    fireEvent.keyUp(file());
    expect(screen.getByRole("button", { name: /^lint/ }).getAttribute("aria-pressed")).toBe("true");
    expect(screen.getByRole("button", { name: /^build image/ }).getAttribute("aria-pressed")).toBe("false");
    expect(screen.getByRole("region", { name: "Main options of lint" })).toBeTruthy();
    const none = file().value.length;
    file().setSelectionRange(none, none);
    fireEvent.click(file());
  });

  it("changes the file when a chip changes, and the chip when the file changes", async () => {
    open("catalog-build", "both");
    fireEvent.click(await screen.findByRole("button", { name: /^test/ }));
    const chips = screen.getByRole("region", { name: "Main options of test" });
    fireEvent.change(within(chips).getByLabelText("Coverage at least (%)"), { target: { value: "90" } });
    expect(file().value).toContain("coverage: 90");
    fireEvent.change(file(), { target: { value: file().value.replace("coverage: 90", "coverage: 95") } });
    await settle();
    expect(
      (
        within(screen.getByRole("region", { name: "Main options of test" })).getByLabelText(
          "Coverage at least (%)",
        ) as HTMLInputElement
      ).value,
    ).toBe("95");
    fireEvent.click(within(chips).getByRole("button", { name: "more…" }));
    expect(screen.getByRole("complementary", { name: "Options of test" })).toBeTruthy();
    fireEvent.click(
      within(screen.getByRole("complementary", { name: "Options of test" })).getByRole("button", {
        name: "Close the options",
      }),
    );
    expect(screen.queryByRole("region", { name: "Main options of test" })).toBeNull();
  });

  it("edits a text chip, a number that is not a number and a choice chip, and clears them", async () => {
    open("catalog-build", "both");
    fireEvent.click(await screen.findByRole("button", { name: /^build image/ }));
    const chips = () => screen.getByRole("region", { name: /Main options of/ });
    fireEvent.change(within(chips()).getByLabelText("Image name"), { target: { value: "web" } });
    expect(file().value).toContain("image: web");
    fireEvent.change(within(chips()).getByLabelText("Image name"), { target: { value: "" } });
    expect(file().value).not.toContain("image: web");
    fireEvent.click(screen.getByRole("button", { name: /^test/ }));
    fireEvent.change(within(chips()).getByLabelText("Coverage at least (%)"), { target: { value: "lots" } });
    expect(file().value).toContain("coverage: lots");
    fireEvent.click(screen.getByRole("button", { name: /no new critical or high findings/ }));
    fireEvent.change(within(chips()).getByLabelText("Fail on"), { target: { value: "medium" } });
    expect(file().value).toContain("fail_on: medium");
    fireEvent.change(within(chips()).getByLabelText("Fail on"), { target: { value: "" } });
    expect(file().value).not.toContain("fail_on");
  });

  it("undoes the last change wherever it was made, with the keys and the button", async () => {
    open("catalog-build", "both");
    fireEvent.click(await screen.findByRole("button", { name: /^test/ }));
    const chips = screen.getByRole("region", { name: "Main options of test" });
    const original = file().value;
    fireEvent.change(within(chips).getByLabelText("Coverage at least (%)"), { target: { value: "90" } });
    fireEvent.click(screen.getByRole("button", { name: /^build image/ }));
    fireEvent.click(
      within(screen.getByRole("region", { name: "Main options of build image" })).getByRole("button", {
        name: "more…",
      }),
    );
    fireEvent.click(screen.getByRole("button", { name: "Move up" }));
    expect(file().value).not.toBe(original);
    fireEvent.keyDown(file(), { key: "z", ctrlKey: true });
    expect(file().value).toContain("coverage: 90");
    fireEvent.keyDown(file(), { key: "z", ctrlKey: true });
    expect(file().value).toBe(original);
    fireEvent.keyDown(file(), { key: "z", ctrlKey: true, shiftKey: true });
    expect(file().value).toContain("coverage: 90");
    fireEvent.keyDown(file(), { key: "y", metaKey: true });
    expect(file().value).not.toBe(original);
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(file().value).toBe(original);
    fireEvent.click(screen.getByRole("button", { name: "Redo" }));
    expect(file().value).not.toBe(original);
  });

  it("indents with Tab, and lets Tab leave after Escape", async () => {
    open("catalog-build", "file");
    await screen.findByLabelText("The file");
    file().setSelectionRange(0, 0);
    fireEvent.keyDown(file(), { key: "Tab" });
    expect(file().value.startsWith("  ")).toBe(true);
    fireEvent.keyDown(file(), { key: "Escape" });
    const before = file().value;
    fireEvent.keyDown(file(), { key: "Tab" });
    expect(file().value).toBe(before);
    fireEvent.change(file(), { target: { value: before } });
    expect(screen.queryByRole("region", { name: /^Runway of/ })).toBeNull();
  });

  it("starts in the mode the address names, and shows the runway alone by default", async () => {
    open("catalog-build", "file");
    await screen.findByLabelText("The file");
    cleanup();
    open("catalog-build", "runway");
    expect(await screen.findByRole("region", { name: /^Runway of/ })).toBeTruthy();
    expect(screen.queryByLabelText("The file")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "File" }));
    expect(screen.getByLabelText("The file")).toBeTruthy();
    expect(screen.queryByRole("region", { name: /^Runway of/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Both" }));
    expect(screen.getByRole("region", { name: /^Runway of/ })).toBeTruthy();
  });

  it("warns before leaving a page with changes that are not committed, and not otherwise", async () => {
    open("catalog-build", "both");
    await screen.findByRole("region", { name: /^Runway of/ });
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    navigate("/elsewhere");
    expect(confirm).not.toHaveBeenCalled();
    expect(window.location.pathname).toBe("/elsewhere");
    window.history.replaceState(null, "", "/pipelines/catalog-build?view=both");
    fireEvent.change(file(), { target: { value: `${file().value}# a note\n` } });
    await settle();
    const closing = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(closing);
    expect(closing.defaultPrevented).toBe(true);
    navigate("/elsewhere");
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("not committed"));
    expect(window.location.pathname).toBe("/pipelines/catalog-build");
    confirm.mockReturnValue(true);
    navigate("/elsewhere");
    expect(window.location.pathname).toBe("/elsewhere");
  });

  it("stops warning once the change is discarded", async () => {
    open("catalog-build", "both");
    await screen.findByRole("region", { name: /^Runway of/ });
    fireEvent.change(file(), { target: { value: `${file().value}# a note\n` } });
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Discard" }));
    const closing = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(closing);
    expect(closing.defaultPrevented).toBe(false);
    expect(file().value).not.toContain("# a note");
  });
});

describe("the runway drawn from the definition", () => {
  it("paints a hold across the runway, markers side by side, and starts at the threshold", async () => {
    await samplePipelines.save(
      "reports-console-build",
      (await samplePipelines.get("reports-console-build", new AbortController().signal))?.text ?? "",
    );
    open("reports-console-build", "runway");
    const runway = await screen.findByRole("region", { name: /^Runway of/ });
    expect(within(runway).getByText("approval").closest(".rw-name")?.textContent).toBe("Hold · approval");
    expect(within(runway).getByRole("group", { name: "Together" })).toBeTruthy();
    expect(runway.querySelector(".rw-threshold")).not.toBeNull();
    expect(within(runway).getByText("Lift-off")).toBeTruthy();
    expect(within(runway).getByText("Starts on push, pull request")).toBeTruthy();
    expect(runway.querySelectorAll(".rw-marker.hold")).toHaveLength(2);
    expect(runway.querySelector(".rw-line.lit")).toBeNull();
  });
});

function run(pipeline: string, number: number) {
  vi.stubEnv("VITE_SAMPLE_DATA", "1");
  return render(
    <Params value={{ pipeline, number: String(number) }}>
      <RunPage />
    </Params>,
  );
}

describe("the runway of a run", () => {
  it("lights the centerline to the last step that passed, and marks the step that failed", async () => {
    run("catalog-build", 98);
    const runway = await screen.findByRole("region", { name: /^Runway of/ }, { timeout: 5000 });
    await waitFor(() => expect(runway.querySelectorAll(".rw-marker.failed")).toHaveLength(1));
    expect(runway.querySelectorAll(".rw-marker.ok").length).toBeGreaterThan(0);
    const lit = runway.querySelectorAll(".rw-line.lit").length;
    expect(lit).toBeGreaterThan(0);
    expect(runway.querySelectorAll(".rw-marker.skipped").length).toBeGreaterThan(0);
    expect(within(runway).getAllByText('skipped: "test" failed').length).toBeGreaterThan(0);
  });

  it("lights the whole runway for a run that passed", async () => {
    run("delivery-build", 412);
    const runway = await screen.findByRole("region", { name: /^Runway of/ }, { timeout: 5000 });
    await waitFor(() => expect(runway.querySelectorAll(".rw-marker.ok").length).toBeGreaterThan(3));
    expect(runway.querySelectorAll(".rw-marker.failed, .rw-marker.waiting, .rw-marker.running")).toHaveLength(0);
    expect(runway.querySelectorAll(".rw-line.lit").length).toBe(runway.querySelectorAll(".rw-line").length);
  });

  it("shows a run that waits at a hold, with who it waits for, and one that is running", async () => {
    run("reports-console-build", 12);
    const runway = await screen.findByRole("region", { name: /^Runway of/ }, { timeout: 5000 });
    await waitFor(() => expect(within(runway).getByText("waiting for owners")).toBeTruthy());
    expect(runway.querySelectorAll(".rw-marker.hold.waiting")).toHaveLength(1);
    expect(screen.getByText("Waiting")).toBeTruthy();
    cleanup();
    run("checkout-build", 214);
    const live = await screen.findByRole("region", { name: /^Runway of/ }, { timeout: 5000 });
    await waitFor(() => expect(live.querySelectorAll(".rw-marker.running")).toHaveLength(1));
  });
});

describe("a file the editor will not change", () => {
  it("opens one larger than the server reads as read-only, and says why", async () => {
    const name = "delivery-build";
    const big = `# ${"x".repeat(300_000)}\nsteps: []\n`;
    const was = (await samplePipelines.get(name, new AbortController().signal))?.text ?? "";
    samplePipelines.save(name, big);
    open(name, "runway");
    expect(await screen.findByText(/larger than 256 KiB/)).toBeTruthy();
    expect((screen.getByLabelText("The file") as HTMLTextAreaElement).readOnly).toBe(true);
    samplePipelines.save(name, was);
  });

  it("lets Tab leave only until the box loses the focus, and says so while it does", async () => {
    open("checkout-build", "file");
    await screen.findByLabelText("The file");
    fireEvent.keyDown(file(), { key: "Escape" });
    expect(screen.getByText(/Tab now leaves the box/)).toBeTruthy();
    fireEvent.blur(file());
    expect(screen.queryByText(/Tab now leaves the box/)).toBeNull();
  });

  it("ignores something dropped on the runway that is not a step", async () => {
    open("catalog-build", "runway");
    const marker = await screen.findByRole("button", { name: /^build image/ });
    const data = { getData: () => "not a step", setData: () => undefined };
    fireEvent.drop(marker, { dataTransfer: data });
    fireEvent.drop(screen.getAllByRole("button", { name: "Add a step here" })[1] as HTMLElement, {
      dataTransfer: { getData: () => '{"nope":1}', setData: () => undefined },
    });
    expect(screen.queryByRole("region", { name: "Unsaved changes" })).toBeNull();
  });
});
