import { act, cleanup, fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { ApiError } from "../api/http.ts";
import { fakeServer } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { navigate } from "../kit/Link.tsx";
import { asMember } from "../pages/testing.member.ts";
import { Editor, type EditorProps } from "./Editor.tsx";
import { RunPage } from "./RunPage.tsx";
import { sampleCheck } from "./sample.ts";
import type { Saving } from "./saving.ts";
import { useHistory } from "./useHistory.ts";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  cleanup();
});

const text = `# the build
on:
  push: {}
steps:
  - name: build
    image: a.example/go:1
    run: make build
  - parallel:
      - name: lint
        image: a.example/go:1
        run: make lint
      - name: test
        image: a.example/go:1
        run: make test
  - name: package
    image: a.example/go:1
    run: make package
`;

const clean: Schemas["DefinitionChecked"] = {
  valid: true,
  problems: [],
  graph: { starts_on: ["push"], stages: [], steps: [{ name: "checkout", kind: "checkout", needs: [], stage: 1 }] },
};

function open(view: string, props: Partial<EditorProps> = {}) {
  window.history.replaceState(null, "", `/pipelines/payments?view=${view}`);
  return render(
    <Editor
      name="payments"
      at={{ path: ".launchway/pipeline.yaml", branch: "main", blob: "abc" }}
      initial={text}
      fallback="default"
      validate={() => Promise.resolve(clean)}
      {...props}
    />,
  );
}

const file = () => screen.getByLabelText("The file") as HTMLTextAreaElement;
const type = (value: string) => fireEvent.change(file(), { target: { value } });
const marker = (name: string) => screen.getByRole("button", { name: new RegExp(`^${name}`) });
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
const panel = () => screen.getByRole("complementary", { name: /^Options of/ });
const box = (label: string) => within(panel()).getByLabelText(label) as HTMLInputElement;
const write = (label: string, value: string) => fireEvent.change(box(label), { target: { value } });
const leave = (label: string) => fireEvent.blur(box(label));

describe("the one history", () => {
  it("undoes and redoes, joins quick changes to the same thing, and starts again", () => {
    const { result } = renderHook(() => useHistory("a"));
    act(() => result.current.commit("b", "k"));
    act(() => result.current.commit("c", "k"));
    act(() => result.current.undo());
    expect(result.current.text).toBe("a");
    act(() => result.current.redo());
    expect(result.current.text).toBe("c");
    act(() => result.current.commit("c"));
    act(() => result.current.undo());
    act(() => result.current.undo());
    act(() => result.current.redo());
    act(() => result.current.commit("d"));
    act(() => result.current.commit("e"));
    act(() => result.current.reset("z"));
    expect(result.current).toMatchObject({ text: "z", canUndo: false, canRedo: false });
  });
});

describe("the runway and the file, one text", () => {
  it("shows the runway alone by default, and says the code is fetched first", async () => {
    open("nothing", { number: 214 });
    expect(await screen.findByText("Your code is fetched before the first step.")).toBeTruthy();
    expect(screen.queryByLabelText("The file")).toBeNull();
    expect(screen.getByText("214", { exact: false })).toBeTruthy();
    expect(screen.getByText(/Select a step/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Save…" })).toBeNull();
  });

  it("adds a step by the labelled button at the end of the runway", async () => {
    open("both");
    await screen.findByText("Your code is fetched before the first step.");
    press("Add a step");
    expect(file().value.indexOf("- name: new-step")).toBeGreaterThan(file().value.indexOf("- name: package"));
  });

  it("says what a step with no image runs in, and keeps an empty condition behind more", async () => {
    open("both", { initial: "defaults:\n  image: a.example/base:1\nsteps:\n  - name: build\n    run: make\n" });
    fireEvent.click(marker("build"));
    const chips = screen.getByRole("region", { name: "Main options of build" });
    expect(within(chips).getByLabelText("Image").getAttribute("placeholder")).toBe(
      "a.example/base:1, from the defaults",
    );
    expect(within(chips).queryByLabelText("Only when")).toBeNull();
    press("more…");
    expect(box("In which image?").placeholder).toBe("a.example/base:1, from the defaults");
    fireEvent.change(within(chips).getByLabelText("Only when"), { target: { value: "flight.branch == 'main'" } });
    press("more…");
    const when = within(chips).getByLabelText("Only when");
    fireEvent.focus(when);
    fireEvent.change(when, { target: { value: "" } });
    expect(within(chips).getByLabelText("Only when")).toBeTruthy();
  });

  it("says which container a step runs in, and has no box for an image it cannot have", async () => {
    open("both", {
      initial:
        "defaults:\n  container: go\ncontainers:\n  go:\n    image: a.example/go:1\nsteps:\n  - name: build\n    container: go\n    run: make\n  - name: lint\n    run: make lint\n",
    });
    fireEvent.click(marker("build"));
    const chips = screen.getByRole("region", { name: "Main options of build" });
    expect(within(chips).queryByLabelText("Image")).toBeNull();
    press("more…");
    expect(screen.getByText(/It runs in the container go/)).toBeTruthy();
    expect(screen.queryByLabelText("In which image?")).toBeNull();
    fireEvent.click(marker("lint"));
    expect(
      within(screen.getByRole("region", { name: "Main options of lint" }))
        .getByLabelText("Image")
        .getAttribute("placeholder"),
    ).toBe("the container go, from the defaults");
  });

  it("redraws the runway as the file is typed, and keeps the last one when it cannot be drawn", async () => {
    open("both");
    type(text.replaceAll("package", "publish"));
    expect(marker("publish")).toBeTruthy();
    type(`${text}  bad: &x 1\n`);
    expect(screen.getByRole("list", { name: "Problems in the file" }).textContent).toMatch(/Line 18:.*anchor/);
    expect(screen.getByText(/last one that could be drawn/)).toBeTruthy();
    expect(marker("publish")).toBeTruthy();
  });

  it("shows the server's problems at their lines, and in the options of the step", async () => {
    const problems = [
      { severity: "error" as const, code: "x", message: "The image needs a tag.", suggestion: "Add one.", line: 6 },
      { severity: "warning" as const, code: "y", message: "Whole file." },
    ];
    open("runway", { validate: () => Promise.resolve({ valid: false, problems }) });
    const list = await screen.findByRole("list", { name: "Problems in the file" });
    expect(list.textContent).toBe("Line 6: The image needs a tag. Add one.Whole file.");
    fireEvent.click(marker("build"));
    expect(panel().textContent).toContain("The image needs a tag.");
  });

  it("says when the server could not be asked", async () => {
    open("file", { validate: () => Promise.reject(new Error("no")) });
    expect(await screen.findByText(/could not be asked/)).toBeTruthy();
  });

  it("selects a step's lines when its marker is clicked, and a step when the cursor is in its lines", () => {
    open("both");
    fireEvent.click(marker("package"));
    expect(screen.getByRole("region", { name: "Main options of package" })).toBeTruthy();
    expect(document.querySelectorAll(".edit-line.sel")).toHaveLength(3);
    file().setSelectionRange(text.indexOf("make lint"), text.indexOf("make lint"));
    fireEvent.click(file());
    expect(screen.getByRole("region", { name: "Main options of lint" })).toBeTruthy();
    file().setSelectionRange(0, 0);
    fireEvent.keyUp(file());
    expect(screen.getByRole("region", { name: "Main options of lint" })).toBeTruthy();
  });

  it("changes the file from a chip, opens more options, and shows nothing for a step on one line", () => {
    open("both");
    fireEvent.click(marker("build"));
    const chips = screen.getByRole("region", { name: "Main options of build" });
    fireEvent.change(within(chips).getByLabelText("Command"), { target: { value: "make all" } });
    expect(file().value).toBe(text.replace("make build", "make all"));
    press("more…");
    expect(panel()).toBeTruthy();
    type("steps:\n  - {name: build, run: make}\n");
    expect(within(screen.getByRole("region", { name: /^Main/ })).queryByLabelText("Command")).toBeNull();
    expect(panel().textContent).toContain("This step is written in a form");
  });

  it("changes every option of a step from the panel", () => {
    open("runway");
    fireEvent.click(marker("build"));
    write("What should it run?", "make everything");
    write("In which image?", "a.example/go:2");
    press("More options");
    write("Description", "Builds");
    write("Only when", "flight.branch == 'main'");
    write("Stop after", "10m");
    leave("Stop after");
    write("Waits for", "nope");
    leave("Waits for");
    expect(panel().textContent).toContain("nope is not another step");
    write("Waits for", "");
    leave("Waits for");
    write("Name", "Bad Name");
    leave("Name");
    expect(panel().textContent).toContain("Use lower-case letters");
    write("Name", "lint");
    leave("Name");
    expect(panel().textContent).toContain("Another step has that name");
    write("Name", "compile");
    fireEvent.submit(box("Name").closest("form") as HTMLFormElement);
    expect(screen.getByRole("complementary", { name: "Options of compile" })).toBeTruthy();
    press("See the change");
    const seen = screen.getByRole("region", { name: "The change in the file" }).textContent;
    for (const line of ["name: compile", "make everything", "go:2", "description: Builds", "timeout: 10m", "when:"]) {
      expect(seen).toContain(line);
    }
    press("Fewer options");
    press("Close the options");
    expect(screen.queryByRole("complementary", { name: /^Options of/ })).toBeNull();
  });

  it("names forms it does not change", () => {
    open("runway", {
      initial:
        "steps:\n  - name: a\n    run: >\n      x\n    image: a\n      b\n    description: a\n      b\n    when:\n      if: >\n        flight.branch\n    timeout: 1\n      m\n",
    });
    fireEvent.click(marker("a"));
    press("More options");
    for (const what of ["The command", "The image", "The description", "The condition", "The time limit"]) {
      expect(panel().textContent).toContain(`${what} is written in a form`);
    }
  });

  it("moves, groups, adds and removes steps, and takes each back with undo", () => {
    open("runway");
    const order = () => [...document.querySelectorAll(".rw-name")].map((n) => n.textContent);
    fireEvent.click(marker("package"));
    press("Move up");
    expect(order()).toEqual(["build", "package", "lint", "test"]);
    press("Undo");
    press("Run together with the step before");
    expect(order()).toEqual(["build", "lint", "test", "package"]);
    expect(screen.getByRole("button", { name: "Run on its own" })).toBeTruthy();
    press("Run on its own");
    expect(screen.getByRole("button", { name: "Run together with the step before" })).toBeTruthy();
    press("Move down");
    expect(screen.getByText(/cannot be made from here/)).toBeTruthy();
    fireEvent.click(marker("build"));
    press("Run together with the step before");
    expect(screen.getByText(/cannot be made from here/)).toBeTruthy();
    press("Remove");
    expect(order()).toEqual(["lint", "test", "package"]);
    fireEvent.click(screen.getAllByRole("button", { name: "Add a step here" })[0] as HTMLElement);
    expect(order()).toEqual(["new-step", "lint", "test", "package"]);
    fireEvent.click(screen.getAllByRole("button", { name: "Add a step here" }).at(-1) as HTMLElement);
    expect(order()).toContain("new-step-2");
    expect(screen.getByRole("region", { name: "Unsaved changes" })).toBeTruthy();
    press("Discard");
    expect(order()).toEqual(["build", "lint", "test", "package"]);
    expect(screen.queryByRole("region", { name: "Unsaved changes" })).toBeNull();
  });

  it("moves a step by dragging it to a gap or onto another step, and ignores what is not a step", () => {
    open("runway");
    let held = "";
    const dataTransfer = {
      setData: (_: string, v: string) => {
        held = v;
      },
      getData: () => held,
    };
    const gaps = () => screen.getAllByRole("button", { name: "Add a step here" });
    fireEvent.dragStart(marker("package"), { dataTransfer });
    fireEvent.dragOver(gaps()[0] as HTMLElement);
    fireEvent.drop(gaps()[0] as HTMLElement, { dataTransfer });
    expect(document.querySelector(".rw-name")?.textContent).toBe("package");
    fireEvent.dragStart(marker("package"), { dataTransfer });
    fireEvent.dragOver(marker("build"));
    fireEvent.drop(marker("build"), { dataTransfer });
    expect(screen.getAllByRole("group", { name: "Together" })).toHaveLength(2);
    fireEvent.dragStart(marker("build"), { dataTransfer });
    fireEvent.drop(gaps().at(-1) as HTMLElement, { dataTransfer });
    held = "not a step";
    fireEvent.drop(marker("build"), { dataTransfer });
    held = '{"nope":1}';
    fireEvent.drop(gaps()[1] as HTMLElement, { dataTransfer });
    expect(screen.getAllByRole("group", { name: "Together" }).length).toBeGreaterThan(0);
  });

  it("undoes and redoes with the keys, wherever the change was made", () => {
    open("both");
    type(text.replace("make build", "make typed"));
    fireEvent.keyDown(file(), { key: "z", ctrlKey: true });
    expect(file().value).toBe(text);
    fireEvent.keyDown(file(), { key: "z", ctrlKey: true, shiftKey: true });
    expect(file().value).toContain("make typed");
    fireEvent.keyDown(file(), { key: "z", metaKey: true });
    fireEvent.keyDown(file(), { key: "y", ctrlKey: true });
    fireEvent.keyDown(file(), { key: "a", ctrlKey: true });
    expect(file().value).toContain("make typed");
    press("Undo");
    press("Redo");
    expect(file().value).toContain("make typed");
  });

  it("indents with Tab, and lets Tab leave after Escape until the box loses the focus", async () => {
    open("file");
    file().setSelectionRange(0, 0);
    fireEvent.keyDown(file(), { key: "Tab" });
    expect(file().value.startsWith("  #")).toBe(true);
    await act(() => new Promise((r) => requestAnimationFrame(r)));
    fireEvent.keyDown(file(), { key: "Escape" });
    expect(screen.getByText(/Tab now leaves the box/)).toBeTruthy();
    fireEvent.blur(file());
    expect(screen.queryByText(/Tab now leaves the box/)).toBeNull();
  });

  it("switches the view", () => {
    open("runway");
    press("File");
    expect(file()).toBeTruthy();
    press("Both");
    expect(marker("build")).toBeTruthy();
    fireEvent.click(marker("build"));
    press("Runway");
    press("Show in the file");
    expect(file()).toBeTruthy();
  });

  it("warns before leaving with changes, and not once they are discarded", () => {
    const confirm = vi.fn().mockReturnValue(false);
    vi.stubGlobal("confirm", confirm);
    open("file");
    const calm = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(calm);
    expect(calm.defaultPrevented).toBe(false);
    type(`${text}\n`);
    const warned = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(warned);
    expect(warned.defaultPrevented).toBe(true);
    navigate("/pipelines");
    expect(confirm).toHaveBeenCalledOnce();
    press("Discard");
    navigate("/pipelines");
    expect(confirm).toHaveBeenCalledOnce();
  });
});

describe("taking the file away", () => {
  it("copies it, and says when the browser does not let it", async () => {
    const writeText = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("no"));
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    open("runway");
    press("Copy the file");
    expect(await screen.findByText("Copied.")).toBeTruthy();
    expect(writeText).toHaveBeenCalledWith(text);
    press("Copy the file");
    expect(await screen.findByText(/did not let the page copy/)).toBeTruthy();
  });

  it("downloads it under its own name", () => {
    const create = vi.fn().mockReturnValue("blob:x");
    const revoke = vi.fn();
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke }));
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    open("runway", { at: { path: "p.yaml", branch: "main" } });
    press("Download");
    expect(create).toHaveBeenCalledOnce();
    expect(click).toHaveBeenCalledOnce();
    expect(revoke).toHaveBeenCalledWith("blob:x");
  });
});

describe("saving, where the server can commit", () => {
  const change = () => type(text.replace("make build", "make all"));
  const made = { commit: "c".repeat(40), branch: "main", base_moved: false, repeated: false };
  const gone = (status: number, violations: readonly { pointer: string; message: string }[] = [], detail = null) =>
    new ApiError({
      kind: status === 409 ? "conflict" : status === 404 ? "not_found" : "unprocessable",
      status,
      code: null,
      detail,
      requestId: null,
      violations,
      retryAfter: null,
    });
  const lost = () =>
    new ApiError({
      kind: "no_answer",
      status: null,
      code: null,
      detail: null,
      requestId: null,
      violations: [],
      retryAfter: null,
    });
  const theirs = { content: text.replace("make build", "make theirs"), blob: "def", commit: "e".repeat(40) };

  function target(commit: Saving["commit"], read: Saving["read"] = async () => ({ ...theirs, blob: "abc" })) {
    const onSaved = vi.fn();
    const onTheirs = vi.fn();
    const saving: Saving = { repository: "payments", commit, read, head: async () => theirs.commit };
    open("file", { save: { saving, commit: "a".repeat(40), target: "main", onSaved, onTheirs } });
    change();
    press("Save…");
    return { onSaved, onTheirs };
  }

  const where = (value: string) => fireEvent.change(screen.getByLabelText("Where to commit"), { target: { value } });

  it("proposes a new branch with a pull request, naming what was read", async () => {
    const commit = vi.fn<Saving["commit"]>(async () => made);
    const { onSaved } = target(commit);
    press("Commit");
    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
    expect(commit.mock.calls[0]?.[0]).toEqual({
      branch: "main",
      new_branch: expect.stringMatching(/^pipeline\/payments-[0-9a-f]{8}$/),
      title: "payments: change the pipeline",
      pull_request: { target_branch: "main" },
      base: "a".repeat(40),
      changes: [
        {
          action: "update",
          path: ".launchway/pipeline.yaml",
          blob: "abc",
          text: text.replace("make build", "make all"),
        },
      ],
    });
    expect(screen.queryByRole("region", { name: "Unsaved changes" })).toBeNull();
  });

  it("sends the same request again after no answer, so one commit is made", async () => {
    const commit = vi.fn<Saving["commit"]>(async () => made).mockRejectedValueOnce(lost());
    const { onSaved } = target(commit);
    where("same");
    press("Commit");
    expect(await screen.findByText("No answer from the server")).toBeTruthy();
    press("Commit");
    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
    expect(commit.mock.calls[1]?.[0]).toEqual(commit.mock.calls[0]?.[0]);
    expect(commit.mock.calls[0]?.[0].new_branch).toBeUndefined();
    expect(commit.mock.calls[0]?.[0].pull_request).toBeUndefined();
  });

  it("tells of a change by someone else, shows theirs, and keeps mine only when asked", async () => {
    const commit = vi
      .fn<Saving["commit"]>(async () => made)
      .mockRejectedValueOnce(gone(409, [{ pointer: "/changes/0", message: "changed" }]));
    const { onSaved } = target(commit, async () => theirs);
    where("same");
    press("Commit");
    expect(await screen.findByText("Someone else changed this file")).toBeTruthy();
    expect(onSaved).not.toHaveBeenCalled();
    press("See theirs");
    expect(screen.getByRole("region", { name: "What they changed" }).textContent).toContain("make theirs");
    expect(screen.getByRole("region", { name: "What yours would change in theirs" }).textContent).toContain("make all");
    press("Keep mine");
    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
    expect(commit.mock.calls[1]?.[0]).toMatchObject({ base: theirs.commit, changes: [{ blob: "def" }] });
  });

  it("looks before it starts a new branch from a file that has changed, and can take theirs", async () => {
    const commit = vi.fn<Saving["commit"]>(async () => made);
    const { onTheirs } = target(commit, async () => null);
    press("Commit");
    expect(await screen.findByText(/is no longer on main/)).toBeTruthy();
    expect(commit).not.toHaveBeenCalled();
    press("Take theirs and drop mine");
    expect(onTheirs).toHaveBeenCalledOnce();
  });

  it("asks before the browser's back leaves changes behind", () => {
    open("file");
    change();
    const here = window.location.pathname + window.location.search;
    const confirm = vi.fn().mockReturnValueOnce(false).mockReturnValue(true);
    vi.stubGlobal("confirm", confirm);
    window.history.pushState(null, "", "/pipelines");
    window.dispatchEvent(new PopStateEvent("popstate"));
    expect(window.location.pathname + window.location.search).toBe(here);
    window.history.pushState(null, "", "/pipelines");
    window.dispatchEvent(new PopStateEvent("popstate"));
    expect(window.location.pathname).toBe("/pipelines");
    expect(confirm).toHaveBeenCalledTimes(2);
    vi.unstubAllGlobals();
  });

  it("does not offer to save a file the server refuses", async () => {
    const saving: Saving = { repository: "p", commit: vi.fn(), read: vi.fn(), head: vi.fn() };
    open("file", {
      save: { saving, commit: "a".repeat(40), target: "main", onSaved: vi.fn(), onTheirs: vi.fn() },
      validate: () => Promise.resolve({ valid: false, problems: [] }),
    });
    change();
    expect(await screen.findByText(/The server refuses this file/)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Save…" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it.each([
    [404, "You may not save to this repository"],
    [409, "Nothing was saved"],
    [422, "The server refused the commit"],
  ])("says in its own words why a commit answered %i was not made", async (status, title) => {
    target(async () => Promise.reject(gone(status)));
    where("same");
    press("Commit");
    expect(await screen.findByText(title)).toBeTruthy();
    press("Cancel");
    expect(screen.getByRole("region", { name: "Unsaved changes" })).toBeTruthy();
  });
});

describe("a file the editor will not change", () => {
  it("draws nothing of one larger than the server reads, and does not edit it", () => {
    open("runway", { initial: `# ${"x".repeat(300_000)}\nsteps: []\n` });
    expect(screen.getByRole("list", { name: "Problems in the file" }).textContent).toContain("bytes long");
    expect(file().readOnly).toBe(true);
    expect(screen.queryByRole("region", { name: /^Runway of/ })).toBeNull();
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
    expect(runway.querySelectorAll(".rw-line.lit").length).toBeGreaterThan(0);
    expect(runway.querySelectorAll(".rw-marker.skipped").length).toBeGreaterThan(0);
  });

  it("lights the whole runway for a run that passed", async () => {
    run("delivery-build", 412);
    const runway = await screen.findByRole("region", { name: /^Runway of/ }, { timeout: 5000 });
    await waitFor(() => expect(runway.querySelectorAll(".rw-marker.ok").length).toBeGreaterThan(3));
    expect(runway.querySelectorAll(".rw-marker.failed, .rw-marker.waiting, .rw-marker.running")).toHaveLength(0);
    expect(runway.querySelectorAll(".rw-line.lit").length).toBe(runway.querySelectorAll(".rw-line").length);
  });

  it("shows a run that waits, and one that is running", async () => {
    run("reports-console-build", 12);
    const runway = await screen.findByRole("region", { name: /^Runway of/ }, { timeout: 5000 });
    await waitFor(() => expect(within(runway).getByText("waiting for a Station")).toBeTruthy());
    cleanup();
    run("checkout-build", 214);
    const live = await screen.findByRole("region", { name: /^Runway of/ }, { timeout: 5000 });
    await waitFor(() => expect(live.querySelectorAll(".rw-marker.running")).toHaveLength(1));
  });
});

describe("what the sample says of a text", () => {
  it("is what the runway's reader refuses", () => {
    expect(sampleCheck(text).valid).toBe(true);
    expect(sampleCheck("steps: []").problems).toHaveLength(1);
  });
});

describe("where a step runs", () => {
  const org = "/v1/organizations/acme";

  it("offers the pools and the labels there are, and writes what is chosen into the file", async () => {
    fakeServer({
      ...asMember,
      [`GET ${org}/station-pools?limit=100`]: { status: 200, body: { items: [{ id: "p1", name: "cloud" }] } },
      [`GET ${org}/station-pools/p1/stations?limit=100`]: {
        status: 200,
        body: {
          items: [
            { id: "s1", labels: ["gpu"] },
            { id: "s2", labels: ["old"], revoked_at: "2026-01-01T00:00:00Z" },
          ],
        },
      },
    });
    await memberSession.read();
    let written = "";
    open("runway", {
      onText: (next) => {
        written = next;
      },
    });
    fireEvent.click(marker("build"));
    press("More options");
    fireEvent.change(await within(panel()).findByLabelText("Pool of Stations"), { target: { value: "cloud" } });
    await waitFor(() => expect(written).toContain("station: { pool: cloud }"));
    fireEvent.click(await within(panel()).findByLabelText("gpu"));
    await waitFor(() => expect(written).toContain("station: { pool: cloud, labels: [gpu] }"));
    expect(within(panel()).queryByLabelText("old")).toBeNull();
  });
});
