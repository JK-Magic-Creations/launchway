import { useId } from "react";
import { type GraphEdge, type GraphNode, layoutGraph, nodeHeight, nodeWidth } from "./graphLayout.ts";

const titleChars = 24;
const subtitleChars = 28;

function clip(text: string, chars: number): string {
  return text.length <= chars ? text : `${text.slice(0, chars - 1)}…`;
}

/** Graph draws things and the links between them, left to right, laid out from the data. It is a picture: the same links are
 * written under it as a list, so a screen reader and a search find what the drawing shows. */
export function Graph({
  label,
  nodes,
  edges,
}: {
  readonly label: string;
  readonly nodes: readonly GraphNode[];
  readonly edges: readonly GraphEdge[];
}) {
  const arrow = useId();
  const layout = layoutGraph(nodes, edges);
  const names = new Map(nodes.map((n) => [n.id, n.title]));
  return (
    <figure className="graph-box">
      <svg
        className="graph"
        viewBox={`0 0 ${layout.width} ${layout.height}`}
        width={layout.width}
        height={layout.height}
        role="img"
        aria-label={label}
      >
        <defs>
          <marker id={arrow} markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
            <path className="graph-arrow" d="M0 0 8 4 0 8z" />
          </marker>
        </defs>
        {layout.edges.map((e) => (
          <g key={`${e.from}>${e.to}>${e.label}`}>
            <path
              className={e.dashed === true ? "graph-edge dashed" : "graph-edge"}
              d={e.path}
              markerEnd={`url(#${arrow})`}
            />
            <text className="graph-edge-label" x={e.labelX} y={e.labelY}>
              {e.label}
            </text>
          </g>
        ))}
        {layout.nodes.map((n) => (
          <g key={n.id} className={n.mark === undefined ? "graph-node" : `graph-node ${n.mark}`}>
            <title>{`${n.title}: ${n.subtitle}`}</title>
            <rect x={n.x} y={n.y} width={nodeWidth} height={nodeHeight} rx="8" />
            <text className="graph-title" x={n.x + 12} y={n.y + 20}>
              {clip(n.title, titleChars)}
            </text>
            <text className="graph-sub" x={n.x + 12} y={n.y + 37}>
              {clip(n.subtitle, subtitleChars)}
            </text>
          </g>
        ))}
      </svg>
      <figcaption className="visually-hidden">
        <ul>
          {edges.map((e) => (
            <li
              key={`${e.from}>${e.to}>${e.label}`}
            >{`${names.get(e.from) ?? e.from} ${e.label} ${names.get(e.to) ?? e.to}`}</li>
          ))}
        </ul>
      </figcaption>
    </figure>
  );
}
