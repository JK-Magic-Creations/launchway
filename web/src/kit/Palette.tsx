import { type KeyboardEvent, useId, useState } from "react";
import { navigate } from "./Link.tsx";

/** A place the palette can jump to. */
export type PaletteItem = {
  readonly id: string;
  /** The heading it is listed under: "Pages", "Projects". */
  readonly group: string;
  readonly label: string;
  readonly detail?: string;
  readonly to: string;
};

function show(d: HTMLDialogElement | null): (() => void) | undefined {
  if (d === null) {
    return undefined;
  }
  d.showModal();
  return () => d.close();
}

/** matches says whether every word the person typed is in the item's name or its detail, in any case. */
function matches(item: PaletteItem, query: string): boolean {
  const text = `${item.label} ${item.detail ?? ""}`.toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .filter((w) => w !== "")
    .every((w) => text.includes(w));
}

/** Palette is the box that opens with Ctrl K: type, pick with the arrow keys, and Enter goes there. It is the browser's own modal
 * dialog, so the rest of the page cannot be reached while it is open, and Escape closes it. The list is a listbox the input
 * points at, so a screen reader reads the item the arrow keys are on. */
export function Palette({
  items,
  onClose,
  note,
}: {
  readonly items: readonly PaletteItem[];
  readonly onClose: () => void;
  /** One line under the list, such as what is still loading. */
  readonly note?: string;
}) {
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const titleId = useId();
  const listId = useId();
  const found = items.filter((i) => matches(i, query));
  const at = Math.min(active, Math.max(0, found.length - 1));
  const option = (i: number) => `${listId}-${i}`;

  const choose = (item: PaletteItem) => {
    onClose();
    navigate(item.to);
  };
  const key = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const step = e.key === "ArrowDown" ? 1 : -1;
      setActive((at + step + found.length) % Math.max(1, found.length));
    } else if (e.key === "Enter") {
      e.preventDefault();
      const item = found[at];
      if (item !== undefined) {
        choose(item);
      }
    }
  };

  let last = "";
  return (
    <dialog
      ref={show}
      className="dialog palette"
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      <h2 id={titleId} className="visually-hidden">
        Search or jump to
      </h2>
      <input
        type="search"
        className="palette-input"
        placeholder="Search or jump to…"
        aria-label="Search or jump to a page"
        role="combobox"
        aria-expanded={true}
        aria-controls={listId}
        aria-activedescendant={found.length === 0 ? undefined : option(at)}
        aria-autocomplete="list"
        autoComplete="off"
        value={query}
        onChange={(e) => {
          setQuery(e.target.value);
          setActive(0);
        }}
        onKeyDown={key}
      />
      <div id={listId} role="listbox" aria-label="Results" className="palette-list">
        {found.map((item, i) => {
          const heading = item.group !== last;
          last = item.group;
          return (
            <div key={item.id} role="presentation">
              {heading ? <span className="palette-group">{item.group}</span> : null}
              <button
                type="button"
                role="option"
                id={option(i)}
                aria-selected={i === at}
                className="palette-item"
                tabIndex={-1}
                onClick={() => choose(item)}
                onMouseMove={() => setActive(i)}
              >
                <span className="palette-label">{item.label}</span>
                {item.detail === undefined ? null : <span className="palette-detail">{item.detail}</span>}
              </button>
            </div>
          );
        })}
      </div>
      {found.length === 0 ? <p className="palette-note">Nothing matches “{query}”.</p> : null}
      {note === undefined ? null : <p className="palette-note">{note}</p>}
    </dialog>
  );
}
