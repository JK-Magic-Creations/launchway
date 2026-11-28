import type { ReactNode } from "react";
import type { WidgetDef, WidgetScope } from "../../api/dashboard";
import { onLink } from "../../router";
import { terms } from "../../terms";

/** What a widget's scope switch says, in the words of the design: mine, my places, everything I can see. */
export function scopeWords(): Record<WidgetScope, string> {
  return { mine: "Mine", team: terms().say("My {units}"), all: "Everything I can see" };
}

/** The frame of every widget: its title and count, the scope switch where the widget has one, and View all. */
export function Card({ def, count, scope, onScope, href, children, hint, id, title: own }: {
  def: WidgetDef; id?: string; title?: string; count?: string | number | null; scope?: WidgetScope; onScope?: (s: WidgetScope) => void; href?: string; children: ReactNode; hint?: string;
}) {
  const words = scopeWords();
  const title = own || terms().say(def.title);
  return (
    <>
      <div className="wh">
        <h2 id={"w-" + (id ?? def.id)} tabIndex={-1}>{title}{count !== undefined && count !== null && <span className="wn">{count}</span>}</h2>
        {(def.scopes ?? []).length > 0 && scope && (
          <select className="wscope" aria-label={`What ${title} shows`} value={scope} onChange={(e) => onScope?.(e.target.value as WidgetScope)}>
            {(def.scopes ?? []).map((s) => <option key={s} value={s}>{words[s]}</option>)}
          </select>
        )}
        {href && <a className="wmore" href={href} onClick={onLink} aria-label={`View all: ${title}`}>View all</a>}
      </div>
      {hint && <div className="wsub">{hint}</div>}
      <div className="wb">{children}</div>
    </>
  );
}
