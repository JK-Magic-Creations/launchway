import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { DashboardLayout } from "../api/dashboard";
import { defineWidget, type RowView } from "./contract";
import { forget } from "./api";
import { Grid } from "./Grid";
import { registry, registryOf } from "./registry";
import { Shell } from "./Shell";
import { ctxFor } from "./test";
import { Toasts } from "./toast";

// A new widget is one file for the web: here the file is this one, a single defineWidget call, put in a registry, placed on a
// layout and drawn by the shared shell, with no other web file changed. HONEST LIMIT until slice 2 generates internal/api/widgets.json
// from these definitions: pages/Home.tsx still draws only the ids that are in the server's catalog (internal/api/dashboard.go) and
// takes their sizes from it, so on the real Home a new widget also needs one line there. Slice 2 removes that line.

interface Ticket { id: number; title: string; owner: string }
let tickets: Ticket[] | Error = [];
const approve = vi.fn(async (id: number) => { tickets = (tickets as Ticket[]).filter((t) => t.id !== id); return "Ticket closed."; });

const reassign = vi.fn(async (_id: number) => "Ticket reassigned.");
const remove = vi.fn(async (_id: number) => "Ticket deleted.");

const sample = defineWidget<Ticket[]>({
  id: "tickets",
  title: "Open tickets",
  question: "Which tickets are open?",
  sizes: ["m", "l"],
  levels: ["home"],
  load: async () => { if (tickets instanceof Error) throw tickets; return tickets; },
  show: {
    kind: "list",
    rows: (list): RowView[] => list.map((t) => ({
      key: String(t.id), title: t.title, detail: "owned by " + t.owner, status: "wait", href: "/tickets/" + t.id,
      primary: { label: "Close", run: async () => approve(t.id) },
      more: [{ label: "Reassign", run: async () => reassign(t.id) }, { label: "Delete", confirm: { title: "Delete the ticket?", body: "It cannot be undone.", go: "Delete it", danger: true }, run: async () => remove(t.id) }],
    })),
  },
  viewAll: () => "/tickets",
  empty: "No open tickets.",
});

const layout: DashboardLayout = { widgets: [{ id: "tickets", size: "m" }] };
const page = () => {
  const defs = registryOf([sample]);
  return render(
    <><Grid items={layout.widgets} sizeOf={(i) => i.size}>
      {(item, span) => {
        const def = defs.get(item.id)!;
        return <section key={item.id} data-widget={item.id} aria-labelledby={"w-" + item.id} style={{ gridColumn: `span ${span}` }}><Shell def={def} id={item.id} size={item.size} ctx={ctxFor()} /></section>;
      }}
    </Grid><Toasts /></>,
  );
};
afterEach(() => { forget(); approve.mockClear(); reassign.mockClear(); remove.mockClear(); });

describe("a widget defined in one file", () => {
  it("is not one of the shipped ones: nothing else knows it", () => {
    expect(registry.has("tickets")).toBe(false);
  });

  it("draws its loading state, then its rows with title, detail, link and main action", async () => {
    tickets = [{ id: 1, title: "Fix the login", owner: "ana" }, { id: 2, title: "Update the logo", owner: "ben" }];
    const { container } = page();
    expect(container.querySelector(".wskel")).not.toBeNull();
    const card = container.querySelector("section")!;
    expect(await screen.findByRole("heading", { level: 2, name: /Open tickets/ })).toHaveTextContent("Open tickets 2");
    expect(screen.getByRole("link", { name: "Fix the login" })).toHaveAttribute("href", "/tickets/1");
    expect(within(card).getByText("owned by ana")).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: /^Close: / })).toHaveLength(2);
    expect(screen.getByRole("link", { name: "View all: Open tickets" })).toHaveAttribute("href", "/tickets");
    expect(container.querySelector("section")).toHaveStyle({ gridColumn: "span 2" });
  });

  it("runs its main action and reads its data again", async () => {
    tickets = [{ id: 1, title: "Fix the login", owner: "ana" }];
    page();
    await userEvent.click(await screen.findByRole("button", { name: "Close: Fix the login" }));
    expect(approve).toHaveBeenCalledWith(1);
    expect(await screen.findByText("No open tickets.")).toBeInTheDocument();
    expect(screen.getByText("Ticket closed.")).toBeInTheDocument();
  });

  it("puts the other actions in the more menu, and asks before the dangerous one", async () => {
    tickets = [{ id: 1, title: "Fix the login", owner: "ana" }];
    page();
    await userEvent.click(await screen.findByRole("button", { name: "More for Fix the login" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Reassign" }));
    await waitFor(() => expect(reassign).toHaveBeenCalledWith(1));
    expect(await screen.findByText("Ticket reassigned.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "More for Fix the login" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    expect(remove).not.toHaveBeenCalled();
    await userEvent.click(within(screen.getByRole("dialog", { name: "Delete the ticket?" })).getByRole("button", { name: "Delete it" }));
    await waitFor(() => expect(remove).toHaveBeenCalledWith(1));
  });

  it("says when there is nothing", async () => {
    tickets = [];
    page();
    expect(await screen.findByText("No open tickets.")).toBeInTheDocument();
  });

  it("says it could not be loaded, and Try again works", async () => {
    tickets = new Error("the ticket system is away");
    page();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The ticket system is away");
    tickets = [{ id: 3, title: "Back again", owner: "ana" }];
    await userEvent.click(within(alert).getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(screen.getByText("Back again")).toBeInTheDocument());
  });
});
