import type { ReactNode } from "react";
import { type Reference, refName, type Schema } from "./reference.ts";
import "./explorer.css";

/** How deep the explorer draws nested schemas before it says there is more. */
const deepest = 8;

function bounds(s: Schema): string[] {
  const out: string[] = [];
  const say = (key: string, before: string, after = "") => {
    if (typeof s[key] === "number" || typeof s[key] === "string") {
      out.push(`${before} ${String(s[key])}${after}`);
    }
  };
  say("minimum", "at least");
  say("maximum", "at most");
  say("minLength", "at least", " characters");
  say("maxLength", "at most", " characters");
  say("minItems", "at least", " items");
  say("maxItems", "at most", " items");
  say("pattern", "matching");
  return out;
}

/** typeWords says in a few words what a schema allows: its type and format, its closed list, its bounds. */
export function typeWords(reference: Reference, raw: Schema | null): string {
  if (raw === null) {
    return "any value";
  }
  const name = refName(raw);
  const s = reference.resolve(raw) ?? raw;
  const parts: string[] = [];
  if (Array.isArray(s.enum)) {
    parts.push(`one of ${s.enum.map((v) => String(v)).join(", ")}`);
  } else {
    const type = typeof s.type === "string" ? s.type : "any value";
    parts.push(typeof s.format === "string" ? `${type}, ${s.format}` : type);
  }
  parts.push(...bounds(s));
  const said = parts.join("; ");
  return name === null ? said : `${name}: ${said}`;
}

type Props = {
  readonly reference: Reference;
  readonly schema: Schema;
  readonly depth: number;
  readonly seen: readonly string[];
};

function members(p: Props, s: Schema): ReactNode {
  const props =
    typeof s.properties === "object" && s.properties !== null ? (s.properties as Record<string, Schema>) : {};
  const required = new Set(Array.isArray(s.required) ? s.required : []);
  const names = Object.keys(props);
  if (names.length === 0) {
    return null;
  }
  return (
    <ul className="schema">
      {names.map((name) => {
        const child = props[name] ?? {};
        const resolved = p.reference.resolve(child) ?? child;
        return (
          <li key={name}>
            <code>{name}</code> <span className="muted">{required.has(name) ? "required" : "optional"}</span>{" "}
            {typeWords(p.reference, child)}
            {typeof resolved.description === "string" ? <p className="schema-text">{resolved.description}</p> : null}
            <Nested {...p} schema={child} depth={p.depth + 1} />
          </li>
        );
      })}
    </ul>
  );
}

/** Nested draws what is inside a schema: the members of an object and the items of an array, once for each schema it names. */
function Nested(p: Props): ReactNode {
  const name = refName(p.schema);
  if (name !== null && p.seen.includes(name)) {
    return <p className="schema-text muted">The same {name} as above.</p>;
  }
  if (p.depth > deepest) {
    return <p className="schema-text muted">More is nested here than the explorer draws.</p>;
  }
  const s = p.reference.resolve(p.schema) ?? p.schema;
  const seen = name === null ? p.seen : [...p.seen, name];
  if (s.type === "array" && typeof s.items === "object" && s.items !== null) {
    const items = s.items as Schema;
    return (
      <ul className="schema">
        <li>
          <span className="muted">each item</span> {typeWords(p.reference, items)}
          <Nested {...p} schema={items} depth={p.depth + 1} seen={seen} />
        </li>
      </ul>
    );
  }
  return members({ ...p, seen }, s);
}

/** SchemaView draws a schema of the contract: its name, what it allows, its description and what is nested in it. */
export function SchemaView({ reference, schema }: { readonly reference: Reference; readonly schema: Schema | null }) {
  if (schema === null) {
    return <p className="muted">The contract gives no schema.</p>;
  }
  const s = reference.resolve(schema) ?? schema;
  const name = refName(schema);
  return (
    <div className="schema-box">
      <p>
        {name === null ? null : (
          <>
            <code>{name}</code>{" "}
          </>
        )}
        <span className="muted">{typeWords(reference, { ...s, $ref: undefined })}</span>
      </p>
      {typeof s.description === "string" ? <p className="schema-text">{s.description}</p> : null}
      <Nested reference={reference} schema={schema} depth={0} seen={[]} />
    </div>
  );
}
