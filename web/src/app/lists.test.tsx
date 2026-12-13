import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { Component, type ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/http.ts";
import { SelectField } from "../kit/SelectField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { TextField } from "../kit/TextField.tsx";
import { invitationIn, invitationOfLink } from "../pages/invitation.ts";
import { slugError } from "../pages/slug.ts";
import { useKeyset } from "./useKeyset.ts";

type Page<T> = { readonly items: readonly T[]; readonly next?: string };

const refusal = () =>
  new ApiError({
    kind: "unavailable",
    status: 503,
    code: "unavailable",
    detail: null,
    requestId: "req-1",
    violations: [],
    retryAfter: null,
  });

class Boundary extends Component<{ readonly children: ReactNode }, { readonly failed: boolean }> {
  override state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  override render() {
    return this.state.failed ? <p>thrown</p> : this.props.children;
  }
}
function Reads() {
  useKeyset(() => Promise.reject(new TypeError("bug")));
  return null;
}

describe("useKeyset", () => {
  it("reads the first page, then each next one with the cursor the page before gave", async () => {
    const load = vi.fn(
      (cursor: string | undefined): Promise<Page<number>> =>
        Promise.resolve(cursor === undefined ? { items: [1, 2], next: "c" } : { items: [3] }),
    );
    const { result } = renderHook(() => useKeyset(load));
    expect(result.current.state).toBe("loading");
    await waitFor(() => expect(result.current.state).toBe("done"));
    const first = result.current;
    if (first.state !== "done") {
      throw new Error("not read");
    }
    expect(first.items).toEqual([1, 2]);
    expect(first.more).toBe(true);
    act(() => first.readMore());
    await waitFor(() => expect(result.current.state === "done" && result.current.items).toEqual([1, 2, 3]));
    const last = result.current;
    expect(last.state === "done" && last.more).toBe(false);
    act(() => (last.state === "done" ? last.readMore() : undefined));
    expect(load.mock.calls.map((c) => c[0])).toEqual([undefined, "c"]);
  });

  it("never shows nor continues rows read with another reader, as before a filter changed", async () => {
    let answer: (p: Page<string>) => void = () => undefined;
    const first = vi.fn(
      (_cursor: string | undefined): Promise<Page<string>> => Promise.resolve({ items: ["old"], next: "c-old" }),
    );
    const second = vi.fn(
      (_cursor: string | undefined): Promise<Page<string>> =>
        new Promise((r) => {
          answer = r;
        }),
    );
    const { result, rerender } = renderHook(({ load }) => useKeyset(load), { initialProps: { load: first } });
    await waitFor(() => expect(result.current.state).toBe("done"));
    rerender({ load: second });
    expect(result.current.state).toBe("loading");
    act(() => answer({ items: ["new"] }));
    await waitFor(() => expect(result.current.state === "done" && result.current.items).toEqual(["new"]));
    expect(second.mock.calls.map((c) => c[0])).toEqual([undefined]);
  });

  it("throws on what is not a problem of the server", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    render(
      <Boundary>
        <Reads />
      </Boundary>,
    );
    expect(await screen.findByText("thrown")).toBeTruthy();
  });

  it("forgets a page that arrives after the list is gone", async () => {
    let answer: (p: Page<number>) => void = () => undefined;
    const { result, unmount } = renderHook(() =>
      useKeyset(
        () =>
          new Promise<Page<number>>((r) => {
            answer = r;
          }),
      ),
    );
    unmount();
    answer({ items: [1] });
    await Promise.resolve();
    expect(result.current.state).toBe("loading");
  });

  it("forgets a refusal that arrives after the list is gone", async () => {
    let refuse: () => void = () => undefined;
    const { result, unmount } = renderHook(() =>
      useKeyset(
        () =>
          new Promise<Page<number>>((_, r) => {
            refuse = () => r(refusal());
          }),
      ),
    );
    unmount();
    refuse();
    await Promise.resolve();
    expect(result.current.state).toBe("loading");
  });
});

describe("ShowMore", () => {
  it("says how many are shown, and offers more only when there are", () => {
    const onMore = vi.fn();
    const { rerender } = render(<ShowMore shown={3} more={true} reading={false} failed={null} onMore={onMore} />);
    expect(screen.getByText("3 shown, and more after them.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    expect(onMore).toHaveBeenCalledOnce();
    rerender(<ShowMore shown={4} more={false} reading={false} failed={null} onMore={onMore} />);
    expect(screen.getByText("4 shown: the whole list.")).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });
});

describe("TextField", () => {
  it("reads its hint and its error with the box, and marks it invalid", () => {
    render(<TextField label="Slug" value="x" onChange={() => undefined} hint="The hint" error="The error" />);
    const box = screen.getByLabelText("Slug");
    expect(box.getAttribute("aria-invalid")).toBe("true");
    const described = (box.getAttribute("aria-describedby") ?? "")
      .split(" ")
      .map((id) => document.getElementById(id)?.textContent);
    expect(described).toEqual(["The hint", "The error"]);
    expect(box.getAttribute("autocomplete")).toBe("off");
    expect(box.getAttribute("spellcheck")).toBe("false");
  });

  it("has neither hint nor error when it has none, and reports each change", () => {
    const onChange = vi.fn();
    render(<TextField label="Name" value="" onChange={onChange} autoComplete="organization" spellCheck={true} />);
    const box = screen.getByLabelText("Name");
    expect(box.hasAttribute("aria-describedby")).toBe(false);
    expect(box.hasAttribute("aria-invalid")).toBe(false);
    expect(box.getAttribute("autocomplete")).toBe("organization");
    fireEvent.change(box, { target: { value: "Acme" } });
    expect(onChange).toHaveBeenCalledWith("Acme");
  });
});

describe("SelectField", () => {
  it("reports a choice of its list, reads its hint, and ignores a value it does not offer", () => {
    const onChange = vi.fn();
    render(
      <SelectField
        label="Role"
        hint="Who"
        value="a"
        choices={[
          { value: "a", label: "A" },
          { value: "b", label: "B" },
        ]}
        onChange={onChange}
      />,
    );
    const box = screen.getByLabelText("Role");
    expect(document.getElementById(box.getAttribute("aria-describedby") ?? "")?.textContent).toBe("Who");
    fireEvent.change(box, { target: { value: "b" } });
    expect(onChange).toHaveBeenCalledWith("b");
    const odd = document.createElement("option");
    odd.value = "z";
    box.append(odd);
    fireEvent.change(box, { target: { value: "z" } });
    expect(onChange).toHaveBeenCalledOnce();
  });
});

describe("invitations and slugs", () => {
  const text = `lwi_${"a".repeat(86)}`;

  it("find an invitation after # or alone, and nothing else", () => {
    expect(invitationIn(`#${text}`)).toBe(text);
    expect(invitationIn(text)).toBe(text);
    expect(invitationIn(`#${text}x`)).toBeNull();
    expect(invitationIn("")).toBeNull();
    expect(invitationOfLink(`https://example.test/join#${text}`)).toBe(text);
    expect(invitationOfLink("https://example.test/join")).toBeNull();
  });

  it("say what is wrong with a slug, or nothing", () => {
    expect(slugError("acme-2")).toBeNull();
    expect(slugError("")).toBe("Enter the slug.");
    for (const bad of ["Acme", "2acme", "acme-", "a--b", "a".repeat(41)]) {
      expect(slugError(bad)).toMatch(/^A slug is/);
    }
    expect(slugError("a".repeat(40))).toBeNull();
  });
});
