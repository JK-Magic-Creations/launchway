import { createEvent, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/http.ts";
import { Button } from "./Button.tsx";
import { Dialog } from "./Dialog.tsx";
import { EmptyState } from "./EmptyState.tsx";
import { ErrorState, errorTitle } from "./ErrorState.tsx";
import { Icon } from "./Icon.tsx";
import { Link, navigationEvent } from "./Link.tsx";
import { Loading } from "./Loading.tsx";
import { Notice } from "./Notice.tsx";
import { PageHeader } from "./PageHeader.tsx";
import { Pill } from "./Pill.tsx";
import { SearchField } from "./SearchField.tsx";
import { type Secret, SecretField } from "./SecretField.tsx";
import { SelectField } from "./SelectField.tsx";
import { ShowMore } from "./ShowMore.tsx";
import { Table } from "./Table.tsx";
import { TextAreaField } from "./TextAreaField.tsx";
import { TextField } from "./TextField.tsx";
import { Time } from "./Time.tsx";

function apiError(fields: Partial<ConstructorParameters<typeof ApiError>[0]> = {}): ApiError {
  return new ApiError({
    kind: "unavailable",
    status: 503,
    code: "unavailable",
    detail: null,
    requestId: null,
    violations: [],
    retryAfter: null,
    ...fields,
  });
}

describe("Button", () => {
  it("acts on a click and says what it controls", () => {
    const onClick = vi.fn();
    render(
      <Button onClick={onClick} kind="primary" label="Open the menu" expanded={false} controls="m">
        Menu
      </Button>,
    );
    const b = screen.getByRole("button", { name: "Open the menu" });
    expect(b).toHaveProperty("type", "button");
    expect(b.className).toBe("button primary");
    expect(b.getAttribute("aria-expanded")).toBe("false");
    expect(b.getAttribute("aria-controls")).toBe("m");
    fireEvent.click(b);
    expect(onClick).toHaveBeenCalledOnce();
  });
});

describe("Button, busy, unavailable or sending a form", () => {
  it("does nothing while busy, and says so", () => {
    const onClick = vi.fn();
    render(
      <Button onClick={onClick} busy={true}>
        Save
      </Button>,
    );
    const b = screen.getByRole("button", { name: "Save" });
    expect(b.getAttribute("aria-busy")).toBe("true");
    fireEvent.click(b);
    expect(onClick).not.toHaveBeenCalled();
  });

  it("can be unavailable, and can send its form", () => {
    const onSubmit = vi.fn((e: { preventDefault: () => void }) => e.preventDefault());
    render(
      <form onSubmit={onSubmit}>
        <Button disabled={true}>Later</Button>
        <Button submit={true} kind="danger">
          Send
        </Button>
      </form>,
    );
    expect(screen.getByRole("button", { name: "Later" })).toHaveProperty("disabled", true);
    const send = screen.getByRole("button", { name: "Send" });
    expect(send.className).toBe("button danger");
    fireEvent.click(send);
    expect(onSubmit).toHaveBeenCalledOnce();
  });
});

describe("SecretField", () => {
  function field(props: { readonly error?: string } = {}) {
    const handle: { current: Secret | null } = { current: null };
    const view = render(
      <SecretField label="Code" handle={handle} hint="Starts with lwc_." maxLength={80} {...props} />,
    );
    return { handle, view, input: screen.getByLabelText("Code") as HTMLInputElement };
  }

  it("reads what was typed only when asked, and never writes it into the markup", () => {
    const { handle, input, view } = field();
    fireEvent.change(input, { target: { value: "lwc_secret-code" } });
    expect(handle.current?.read()).toBe("lwc_secret-code");
    expect(input.getAttribute("value")).toBeNull();
    expect(view.container.innerHTML).not.toContain("lwc_secret");
    handle.current?.clear();
    expect(input.value).toBe("");
  });

  it("empties the box when it leaves", () => {
    const { input, view } = field();
    fireEvent.change(input, { target: { value: "lwc_secret-code" } });
    view.unmount();
    expect(input.value).toBe("");
  });

  it("reads its hint and its error with the box, marks it invalid, takes the focus, and asks no browser to remember it", () => {
    const { handle, input } = field({ error: "Enter it." });
    const described = (input.getAttribute("aria-describedby") ?? "").split(" ");
    expect(described.map((id) => document.getElementById(id)?.textContent)).toEqual(["Starts with lwc_.", "Enter it."]);
    expect(input.getAttribute("aria-invalid")).toBe("true");
    expect(input.getAttribute("autocomplete")).toBe("off");
    expect(input.getAttribute("spellcheck")).toBe("false");
    handle.current?.focus();
    expect(document.activeElement).toBe(input);
  });

  it("has neither hint nor error when it has none", () => {
    const handle: { current: Secret | null } = { current: null };
    render(<SecretField label="Code" handle={handle} />);
    const input = screen.getByLabelText("Code");
    expect(input.getAttribute("aria-describedby")).toBeNull();
    expect(input.getAttribute("aria-invalid")).toBeNull();
  });
});

describe("Pill", () => {
  it("says its status in words", () => {
    render(<Pill tone="ok">Synced</Pill>);
    expect(screen.getByText("Synced").className).toBe("pill ok");
  });
});

describe("Dialog", () => {
  it("opens as a modal named by its title, and closes on Escape", () => {
    const onClose = vi.fn();
    const { unmount } = render(
      <Dialog title="Confirm" onClose={onClose}>
        <p>Sure?</p>
      </Dialog>,
    );
    const d = screen.getByRole("dialog", { name: "Confirm" });
    expect(d).toHaveProperty("open", true);
    fireEvent(d, new Event("cancel", { cancelable: true }));
    expect(onClose).toHaveBeenCalledOnce();
    unmount();
  });
});

describe("Time, relative", () => {
  it.each([
    ["2026-01-02T11:59:30Z", /30 seconds ago/],
    ["2026-01-02T11:55:00Z", /5 minutes ago/],
    ["2026-01-02T15:00:00Z", /in 3 hours/],
    ["2025-12-30T12:00:00Z", /3 days ago/],
    ["2025-10-02T12:00:00Z", /3 months ago/],
    ["2023-01-02T12:00:00Z", /3 years ago/],
    ["soon", /^soon$/],
  ])("says how long ago or how soon %s is, in the largest unit that fits", (at, words) => {
    vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-01-02T12:00:00Z"));
    const { container } = render(<Time at={at} relative={true} />);
    expect(container.textContent).toMatch(words);
  });

  it("shows the exact time when pointed at", () => {
    const { container } = render(<Time at="2026-01-02T03:04:05Z" relative={true} />);
    const t = container.querySelector("time");
    expect(t?.getAttribute("title")).toMatch(/2026/);
    expect(t?.getAttribute("datetime")).toBe("2026-01-02T03:04:05Z");
  });
});

describe("Time", () => {
  it("keeps the exact moment for machines, and shows what is not a time as sent", () => {
    const { container } = render(
      <>
        <Time at="2026-01-02T03:04:05Z" />
        <Time at="soon" />
      </>,
    );
    const [t, odd] = container.querySelectorAll("time");
    expect(t?.getAttribute("datetime")).toBe("2026-01-02T03:04:05Z");
    expect(t?.textContent).not.toBe("2026-01-02T03:04:05Z");
    expect(odd?.textContent).toBe("soon");
  });
});

describe("Link", () => {
  it("moves without a reload on a plain click and marks the current page", () => {
    const moved = vi.fn();
    window.addEventListener(navigationEvent, moved);
    render(
      <Link to="/installation" current={true} className="x">
        Installation
      </Link>,
    );
    const a = screen.getByRole("link", { name: "Installation" });
    expect(a.getAttribute("href")).toBe("/installation");
    expect(a.getAttribute("aria-current")).toBe("page");
    fireEvent.click(a);
    expect(window.location.pathname).toBe("/installation");
    expect(moved).toHaveBeenCalledOnce();
    window.removeEventListener(navigationEvent, moved);
  });

  it("leaves a click with a modifier to the browser", () => {
    const moved = vi.fn();
    window.addEventListener(navigationEvent, moved);
    render(<Link to="/elsewhere">Elsewhere</Link>);
    const a = screen.getByRole("link", { name: "Elsewhere" });
    expect(a.getAttribute("aria-current")).toBeNull();
    const click = createEvent.click(a, { ctrlKey: true });
    fireEvent(a, click);
    expect(click.defaultPrevented).toBe(false);
    expect(moved).not.toHaveBeenCalled();
    window.removeEventListener(navigationEvent, moved);
  });
});

describe("SearchField", () => {
  it("has a visible label and reports each change", () => {
    const onChange = vi.fn();
    render(<SearchField label="Find" value="" onChange={onChange} hint="Words of the summary" />);
    const input = screen.getByLabelText("Find");
    expect(input.getAttribute("type")).toBe("search");
    expect(document.getElementById(input.getAttribute("aria-describedby") ?? "")?.textContent).toBe(
      "Words of the summary",
    );
    fireEvent.change(input, { target: { value: "ping" } });
    expect(onChange).toHaveBeenCalledWith("ping");
  });

  it("has no description without a hint", () => {
    render(<SearchField label="Name" value="a" onChange={vi.fn()} />);
    expect(screen.getByLabelText("Name").getAttribute("aria-describedby")).toBeNull();
  });
});

describe("PageHeader", () => {
  it("draws the title, the lead, the actions and the help", () => {
    render(<PageHeader title="Home" lead="The state." actions={<span>act</span>} help="Each check is a request." />);
    expect(screen.getByRole("heading", { level: 1, name: "Home" }).getAttribute("tabindex")).toBe("-1");
    expect(screen.getByText("The state.")).toBeTruthy();
    expect(screen.getByText("act")).toBeTruthy();
    expect(screen.getByText("About this page")).toBeTruthy();
    expect(screen.getByText("Each check is a request.")).toBeTruthy();
  });

  it("draws only the title when that is all it has", () => {
    const { container } = render(<PageHeader title="Bare" />);
    expect(container.querySelectorAll("p, details, .page-actions")).toHaveLength(0);
  });
});

describe("EmptyState and Loading", () => {
  it("say why a list is empty", () => {
    render(<EmptyState title="Nothing here">Try other words.</EmptyState>);
    expect(screen.getByRole("heading", { name: "Nothing here" })).toBeTruthy();
    expect(screen.getByText("Try other words.")).toBeTruthy();
  });

  it("draw only the title without a reason", () => {
    const { container } = render(<EmptyState title="Nothing" />);
    expect(container.querySelector("p")).toBeNull();
  });

  it("announce what is being read", () => {
    render(<Loading what="the contract" />);
    expect(screen.getByRole("status").textContent).toBe("Reading the contract…");
  });
});

describe("Notice", () => {
  it("is announced and stays until dismissed", () => {
    const onDismiss = vi.fn();
    render(
      <Notice tone="ok" onDismiss={onDismiss}>
        Checked.
      </Notice>,
    );
    expect(screen.getByRole("status").className).toBe("notice ok");
    fireEvent.click(screen.getByRole("button", { name: "Dismiss this notice" }));
    expect(onDismiss).toHaveBeenCalledOnce();
  });
});

describe("Table", () => {
  it("draws a caption, headings and a row per item", () => {
    render(
      <Table
        caption="Checks"
        columns={[
          { heading: "Name", cell: (r: { n: string }) => r.n },
          { heading: "Length", cell: (r: { n: string }) => r.n.length },
        ]}
        rows={[{ n: "ab" }, { n: "cde" }]}
        rowKey={(r) => r.n}
      />,
    );
    expect(screen.getByRole("table", { name: "Checks" })).toBeTruthy();
    expect(screen.getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["Name", "Length"]);
    expect(screen.getAllByRole("row")).toHaveLength(3);
    expect(screen.getByText("cde")).toBeTruthy();
  });
});

describe("ErrorState", () => {
  it("shows the kind in words, the detail, the fields, when to try again and the request id", () => {
    render(
      <ErrorState
        error={apiError({
          kind: "rate_limited",
          status: 429,
          detail: "Too many.",
          violations: [{ pointer: "/message", message: "too long" }],
          retryAfter: 30,
          requestId: "req-42",
        })}
        action={<button type="button">Retry</button>}
      />,
    );
    expect(screen.getByRole("alert")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Too many requests" })).toBeTruthy();
    expect(screen.getByText("Too many.")).toBeTruthy();
    expect(screen.getByRole("listitem").textContent).toBe("/message: too long");
    expect(screen.getByText("Try again in 30 seconds.")).toBeTruthy();
    expect(screen.getByText("req-42").tagName).toBe("CODE");
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
  });

  it("says a wait of one second in words", () => {
    render(<ErrorState error={apiError({ kind: "rate_limited", status: 429, retryAfter: 1 })} />);
    expect(screen.getByText("Try again in a second.")).toBeTruthy();
  });

  it("leaves out what the error does not have", () => {
    const { container } = render(<ErrorState error={apiError({ kind: "no_answer", status: null })} />);
    expect(container.querySelectorAll("ul, code, .detail")).toHaveLength(0);
    expect(screen.getByRole("heading").textContent).toBe("The server did not answer");
  });

  it.each([
    ["invalid", "The request was not valid"],
    ["unauthenticated", "You are not signed in"],
    ["forbidden", "You may not do this"],
    ["not_found", "Not found"],
    ["conflict", "It changed since you read it"],
    ["unprocessable", "The server refused the request"],
    ["unavailable", "The server cannot take requests now"],
    ["timeout", "The server took too long to answer"],
    ["failed", "Something went wrong on the server"],
  ] as const)("names a %s error %j", (kind, title) => {
    expect(errorTitle(apiError({ kind }))).toBe(title);
  });
});

describe("Icon", () => {
  it("is hidden from screen readers", () => {
    const { container } = render(<Icon name="logo" large={true} />);
    const svg = container.querySelector("svg");
    expect(svg?.getAttribute("aria-hidden")).toBe("true");
    expect(svg?.getAttribute("class")).toBe("icon large");
  });
});

describe("TextField and SelectField, unavailable", () => {
  it("cannot be used, and say why with the box", () => {
    render(
      <>
        <TextField label="Actor" value="" onChange={vi.fn()} hint="Clear the kind first." disabled={true} />
        <SelectField
          label="Kind"
          value="a"
          choices={[{ value: "a", label: "A" }]}
          onChange={vi.fn()}
          hint="Clear the actor first."
          disabled={true}
        />
        <TextField label="From" value="" onChange={vi.fn()} type="datetime-local" />
      </>,
    );
    const actor = screen.getByRole("textbox", { name: "Actor" }) as HTMLInputElement;
    expect(actor.disabled).toBe(true);
    expect(actor.getAttribute("aria-describedby")).not.toBeNull();
    expect(screen.getByRole("combobox", { name: "Kind" })).toHaveProperty("disabled", true);
    expect((screen.getByLabelText("From") as HTMLInputElement).type).toBe("datetime-local");
    expect((screen.getByLabelText("From") as HTMLInputElement).disabled).toBe(false);
  });
});

describe("ShowMore, in an order of its own", () => {
  it("names its next page", () => {
    const onMore = vi.fn();
    render(
      <ShowMore
        shown={2}
        more={true}
        reading={false}
        failed={null}
        onMore={onMore}
        label="Show older"
        after="older ones"
      />,
    );
    expect(screen.getByText("2 shown, and older ones after them.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show older" }));
    expect(onMore).toHaveBeenCalledOnce();
  });
});

describe("Time, exact", () => {
  it("writes the second and names the zone, with the other zone when pointed at", () => {
    render(<Time at="2027-03-04T10:15:07Z" exact="utc" />);
    const t = screen.getByText("Mar 4, 2027, 10:15:07 AM UTC");
    expect(t.getAttribute("dateTime")).toBe("2027-03-04T10:15:07Z");
    expect(t.getAttribute("title")).toMatch(/\d:\d\d:07/);
    render(<Time at="nonsense" exact="local" />);
    expect(screen.getByText("nonsense").getAttribute("title")).toBe("nonsense");
  });
});

describe("TextAreaField", () => {
  it("has a visible label, reads its hint and error with the box, marks it invalid and reports each change", () => {
    const onChange = vi.fn();
    render(
      <TextAreaField
        label="Body"
        value="{}"
        onChange={onChange}
        hint="JSON, as the schema says"
        error="This is not JSON."
      />,
    );
    const box = screen.getByLabelText("Body");
    expect(box.tagName).toBe("TEXTAREA");
    const described = (box.getAttribute("aria-describedby") ?? "").split(" ").map((id) => document.getElementById(id));
    expect(described.map((d) => d?.textContent)).toEqual(["JSON, as the schema says", "This is not JSON."]);
    expect(box.getAttribute("aria-invalid")).toBe("true");
    expect(box.getAttribute("spellcheck")).toBe("false");
    fireEvent.change(box, { target: { value: "[]" } });
    expect(onChange).toHaveBeenCalledWith("[]");
  });

  it("has no description and is not invalid without a hint or an error", () => {
    render(<TextAreaField label="Body" value="" onChange={vi.fn()} />);
    const box = screen.getByLabelText("Body");
    expect(box.getAttribute("aria-describedby")).toBeNull();
    expect(box.getAttribute("aria-invalid")).toBeNull();
  });
});

describe("SelectField, refused", () => {
  it("reads the error that refused the choice with the box, after its hint, and marks it invalid", () => {
    render(
      <SelectField
        label="Reason"
        value="a"
        choices={[{ value: "a", label: "A" }]}
        onChange={vi.fn()}
        hint="Why"
        error="is not one of the reasons"
      />,
    );
    const box = screen.getByLabelText("Reason");
    const described = (box.getAttribute("aria-describedby") ?? "").split(" ").map((id) => document.getElementById(id));
    expect(described.map((d) => d?.textContent)).toEqual(["Why", "is not one of the reasons"]);
    expect(box.getAttribute("aria-invalid")).toBe("true");
  });

  it("is not invalid without an error", () => {
    render(<SelectField label="Reason" value="a" choices={[{ value: "a", label: "A" }]} onChange={vi.fn()} />);
    expect(screen.getByLabelText("Reason").getAttribute("aria-invalid")).toBeNull();
  });
});
