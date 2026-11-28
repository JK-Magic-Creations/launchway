import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NO_FACTS } from "../nav/model";
import { visibleGroups } from "../nav/sidebar";
import { me } from "../test/fixtures";
import { readSource } from "../test/readSource";
import { DoBarButton } from "./DoBarButton";
import { Guide } from "./Guide";
import { InboxLink } from "./InboxLink";

const shellCss = readSource("src/styles/shell.css");
const tokensCss = readSource("src/styles/tokens.css");
const ctx = () => ({ me: me(), facts: NO_FACTS });

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
    if (String(input).includes("/inbox/count")) return json({ unread: 1, waiting: 2 });
    if (String(input).includes("/ai/models")) return json({ models: [], server_can_explain: false });
    return json({});
  }));
});
afterEach(() => vi.unstubAllGlobals());

describe("the search field in the top bar", () => {
  it("is a wide field that says what it does and shows the chord, and opens the Do bar", async () => {
    const open = vi.fn();
    render(<DoBarButton onOpen={open} />);
    const b = screen.getByRole("button", { name: "Search or jump to…" });
    expect(within(b).getByText("Search or jump to…")).toBeInTheDocument();
    expect(within(b).getByText("Ctrl K")).toBeInTheDocument();
    expect(b).toHaveAttribute("aria-keyshortcuts", expect.stringContaining("Control+K"));
    await userEvent.click(b);
    expect(open).toHaveBeenCalledTimes(1);
  });
  it("is not turned into an icon by a width rule above the phone's", () => {
    const css = shellCss;
    // The only place the label may be hidden is nowhere: the field is wide from tablet up, and full width on a phone.
    expect(css).not.toMatch(/\.dobar \.t,\s*\.dobar kbd \{ display: none/);
  });
});

describe("the inbox in the top bar", () => {
  it("is one button: an icon, the word, and the count as plain text, with no second bordered circle", async () => {
    render(<InboxLink current={false} />);
    const a = await screen.findByRole("link", { name: /Inbox 3: 1 unread, 2 waiting on you/ });
    expect(a).toHaveClass("btn");
    expect(a.querySelector(".chip")).toBeNull();
    expect(a).toHaveTextContent(/^Inbox 3$/);
  });
});

describe("navigation links", () => {
  it("are not underlined by the rule for links inside a sentence", () => {
    const rule = tokensCss.split("\n").find((l) => l.includes(".entity-link,") && l.includes("text-decoration: underline"));
    expect(rule).toBeDefined();
    // Any nav, and the Help column's lists of places, are left out of the sentence rule.
    expect(rule).toContain(":not(:is(nav, .mainnav, .rail .do, .rail .where) a)");
  });
});

describe("the Help column's Where things are", () => {
  it("lists the items of the sidebar, in its order and words, and nothing the sidebar hides", () => {
    render(<Guide ctx={ctx()} path="/" explainer={null} onClose={() => {}} />);
    const where = document.querySelector(".where") as HTMLElement;
    const shown = [...where.querySelectorAll("a")].map((a) => [a.querySelector("b")?.textContent, a.getAttribute("href")]);
    const side = visibleGroups(ctx()).flatMap((g) => g.items).filter((i) => i.id !== "home").map((i) => [i.label, i.href]);
    expect(shown).toEqual(side);
    const text = where.textContent ?? "";
    for (const old of ["Code", "Monitoring", "Changes"]) expect(text).not.toContain(old);
    expect(text).not.toMatch(/Repositories and Repositories/);
    expect(shown.map((x) => x[1])).not.toContain("/traffic");
    expect(shown.map((x) => x[1])).not.toContain("/changes");
    // Every place says what it is for.
    for (const a of where.querySelectorAll("a")) expect((a.querySelector("span")?.textContent ?? "").length).toBeGreaterThan((a.querySelector("b")?.textContent ?? "").length + 10);
  });
});
