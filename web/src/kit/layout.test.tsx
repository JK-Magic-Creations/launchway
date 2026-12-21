import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Card } from "./Card.tsx";
import { Cell, Focal, Grid, Page, Row, Split, Stack, Toolbar } from "./layout.tsx";
import { StatTile } from "./StatTile.tsx";

describe("Page", () => {
  it("draws the breadcrumb, the header with its title, line and actions, then the content", () => {
    const { container } = render(
      <Page
        title="Alpha"
        lead="What this is for."
        actions={<button type="button">Do it</button>}
        crumbs={[{ label: "Products", to: "/products" }]}
      >
        <p>Content</p>
      </Page>,
    );
    expect(screen.getByRole("navigation", { name: "Breadcrumb" })).toBeTruthy();
    expect(screen.getByRole("heading", { level: 1, name: "Alpha" })).toBeTruthy();
    expect(screen.getByText("What this is for.")).toBeTruthy();
    expect(container.querySelector(".page-actions")?.textContent).toBe("Do it");
    expect(container.querySelector("[data-kit='page'] > [data-kit='stack']")?.textContent).toBe("Content");
  });

  it("has no breadcrumb or content block when it is given none", () => {
    const { container } = render(<Page title="Alone" />);
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(container.querySelector("[data-kit='stack']")).toBeNull();
  });
});

describe("Stack, Grid, Cell and Split", () => {
  it("puts blocks in a rhythm of the spacing scale", () => {
    const { container } = render(
      <>
        <Stack>x</Stack>
        <Stack gap="loose">y</Stack>
      </>,
    );
    expect([...container.querySelectorAll("[data-kit='stack']")].map((e) => e.className)).toEqual([
      "stack normal",
      "stack loose",
    ]);
  });

  it("gives a block of the grid its columns, as a card, a tile or a cell", () => {
    const { container } = render(
      <Grid>
        <Card title="A" span={8}>
          a
        </Card>
        <StatTile label="B" value="1" span={4} />
        <Cell span={12}>c</Cell>
      </Grid>,
    );
    expect([...container.querySelectorAll("[data-span]")].map((e) => e.getAttribute("data-span"))).toEqual([
      "8",
      "4",
      "12",
    ]);
  });

  it("splits in a ratio, and keeps the first area at the full width when it stands alone", () => {
    const { container } = render(
      <>
        <Split ratio="1:2">
          <p>a</p>
          <p>b</p>
        </Split>
        <Split single={true}>
          <p>c</p>
          {null}
        </Split>
      </>,
    );
    const [two, one] = [...container.querySelectorAll("[data-kit='split']")];
    expect(two?.className).toBe("split r1-2");
    expect(two?.getAttribute("data-ratio")).toBe("1:2");
    expect(one?.className).toBe("split r2-1 single");
  });
});

describe("weights", () => {
  it("marks the focal element, and gives every other block a supporting or quiet weight", () => {
    const { container } = render(
      <>
        <Focal>f</Focal>
        <Card title="A">a</Card>
        <Card title="B" weight="quiet">
          b
        </Card>
        <Card title="C" focal={true}>
          c
        </Card>
        <StatTile label="D" value="1" weight="quiet" />
      </>,
    );
    expect([...container.querySelectorAll("[data-weight]")].map((e) => e.getAttribute("data-weight"))).toEqual([
      "focal",
      "supporting",
      "quiet",
      "focal",
      "quiet",
    ]);
    expect(container.querySelectorAll("[data-focal]")).toHaveLength(2);
  });
});

describe("Focal", () => {
  it("wraps what it holds the same way when it marks nothing, so that it keeps its place and what was typed in it", () => {
    const { container, rerender } = render(
      <Focal on={false}>
        <input aria-label="Name" />
      </Focal>,
    );
    const typed = screen.getByLabelText("Name") as HTMLInputElement;
    typed.value = "kept";
    expect(container.querySelector("[data-focal]")).toBeNull();
    rerender(
      <Focal on={true}>
        <input aria-label="Name" />
      </Focal>,
    );
    expect(container.querySelectorAll("[data-focal]")).toHaveLength(1);
    expect(screen.getByLabelText("Name")).toBe(typed);
  });
});

describe("Row and Toolbar", () => {
  it("lays a line out in columns, and is one link with an address", () => {
    render(
      <>
        <Row columns={4}>
          <span>plain</span>
        </Row>
        <Row columns={5} strip={true} to="/x">
          <span>linked</span>
        </Row>
        <Toolbar>
          <span>filters</span>
        </Toolbar>
      </>,
    );
    expect(screen.getByText("plain").parentElement?.className).toBe("row c4");
    const link = screen.getByRole("link");
    expect(link.className).toBe("row c5 tail link");
    expect(within(link).getByText("linked")).toBeTruthy();
    expect(screen.getByText("filters").parentElement?.className).toBe("toolbar");
  });
});
