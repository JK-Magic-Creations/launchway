/** A thing in the graph: what it is called, and one line saying what kind it is and how it is. */
export type GraphNode = {
  readonly id: string;
  readonly title: string;
  readonly subtitle: string;
  /** neutral by default; "finding" outlines a thing with an open finding, "runs" marks where the software runs. */
  readonly mark?: "finding" | "runs";
};

/** A link between two things, in the direction it was recorded. */
export type GraphEdge = {
  readonly from: string;
  readonly to: string;
  readonly label: string;
  /** A link that is called at run time, not made by a build or a deployment. */
  readonly dashed?: boolean;
};

export const nodeWidth = 188;
export const nodeHeight = 48;
const gapX = 76;
const gapY = 18;
const margin = 8;

/** A node placed: its top-left corner. */
type Placed = GraphNode & { readonly x: number; readonly y: number };
/** An edge drawn: the path, and where its label goes. */
type Drawn = GraphEdge & { readonly path: string; readonly labelX: number; readonly labelY: number };

type Layout = {
  readonly width: number;
  readonly height: number;
  readonly nodes: readonly Placed[];
  readonly edges: readonly Drawn[];
};

/** rankOf puts each node in a column one to the right of every node it depends on: the length of the longest chain that ends in it.
 * A chain that comes back to a node already on it is cut, so a cycle in the data still draws. */
function rankOf(nodes: readonly GraphNode[], edges: readonly GraphEdge[]): Map<string, number> {
  const rank = new Map(nodes.map((n) => [n.id, 0]));
  for (let pass = 0; pass < nodes.length; pass++) {
    let moved = false;
    for (const e of edges) {
      const from = rank.get(e.from);
      const to = rank.get(e.to);
      if (from !== undefined && to !== undefined && to < from + 1 && from + 1 < nodes.length) {
        rank.set(e.to, from + 1);
        moved = true;
      }
    }
    if (!moved) {
      break;
    }
  }
  return rank;
}

/** columnsOf groups the nodes by rank, and orders each column by the average place of the nodes before it, so links cross
 * as little as a single pass can manage; nodes with nothing before them keep the order they were given in. */
function columnsOf(nodes: readonly GraphNode[], edges: readonly GraphEdge[], rank: Map<string, number>): GraphNode[][] {
  const columns: GraphNode[][] = [];
  for (const n of nodes) {
    const r = rank.get(n.id) ?? 0;
    const column = columns[r] ?? [];
    column.push(n);
    columns[r] = column;
  }
  const row = new Map<string, number>();
  const filled = columns.map((c) => c ?? []);
  for (const [r, column] of filled.entries()) {
    const wanted = (n: GraphNode): number => {
      const before = edges.filter((e) => e.to === n.id && (rank.get(e.from) ?? 0) < r).map((e) => row.get(e.from) ?? 0);
      return before.length === 0 ? Number.POSITIVE_INFINITY : before.reduce((a, b) => a + b, 0) / before.length;
    };
    const order = new Map(column.map((n, i) => [n.id, i]));
    column.sort((a, b) => {
      const d = wanted(a) - wanted(b);
      return Number.isNaN(d) || d === 0 ? (order.get(a.id) ?? 0) - (order.get(b.id) ?? 0) : d;
    });
    for (const [i, n] of column.entries()) {
      row.set(n.id, i);
    }
  }
  return filled;
}

function draw(e: GraphEdge, from: Placed, to: Placed): Drawn {
  if (from.x === to.x) {
    // Two things in one column: a straight line from the lower edge of the upper one to the upper edge of the lower one.
    const down = to.y > from.y;
    const x = from.x + nodeWidth / 2;
    const y1 = down ? from.y + nodeHeight : from.y;
    const y2 = down ? to.y : to.y + nodeHeight;
    return { ...e, path: `M${x} ${y1}V${y2}`, labelX: x + 8, labelY: (y1 + y2) / 2 + 4 };
  }
  const x1 = from.x + nodeWidth;
  const y1 = from.y + nodeHeight / 2;
  const x2 = to.x;
  const y2 = to.y + nodeHeight / 2;
  const bend = Math.max(24, (x2 - x1) / 2);
  return {
    ...e,
    path: `M${x1} ${y1}C${x1 + bend} ${y1} ${x2 - bend} ${y2} ${x2} ${y2}`,
    labelX: x1 + 8,
    labelY: Math.min(y1, y2) + (y1 === y2 ? -8 : 14),
  };
}

/** layoutGraph places things in columns from the data alone: left to right along the links, each column centered on the tallest.
 * Nothing about where a thing goes is written down by hand. A link to a thing that is not in the graph is left out. */
export function layoutGraph(nodes: readonly GraphNode[], edges: readonly GraphEdge[]): Layout {
  const rank = rankOf(nodes, edges);
  const columns = columnsOf(nodes, edges, rank);
  const tallest = Math.max(1, ...columns.map((c) => c.length));
  const full = tallest * nodeHeight + (tallest - 1) * gapY;
  const placed = new Map<string, Placed>();
  for (const [c, column] of columns.entries()) {
    const own = column.length * nodeHeight + Math.max(0, column.length - 1) * gapY;
    for (const [i, n] of column.entries()) {
      placed.set(n.id, {
        ...n,
        x: margin + c * (nodeWidth + gapX),
        y: margin + (full - own) / 2 + i * (nodeHeight + gapY),
      });
    }
  }
  const drawn: Drawn[] = [];
  for (const e of edges) {
    const from = placed.get(e.from);
    const to = placed.get(e.to);
    if (from !== undefined && to !== undefined) {
      drawn.push(draw(e, from, to));
    }
  }
  return {
    width: margin * 2 + columns.length * nodeWidth + Math.max(0, columns.length - 1) * gapX,
    height: margin * 2 + full,
    nodes: [...placed.values()],
    edges: drawn,
  };
}
