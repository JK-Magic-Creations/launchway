/** An option of a filter: its name, and how many things it holds when that is known. */
type FilterOption<T extends string> = { readonly id: T; readonly label: string; readonly count?: number };

/** FilterTabs choose which part of a list to show, on the same page. Each is a button that says whether it is pressed. */
export function FilterTabs<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  readonly label: string;
  readonly options: readonly FilterOption<T>[];
  readonly value: T;
  readonly onChange: (id: T) => void;
}) {
  return (
    <fieldset className="filter-tabs">
      <legend className="visually-hidden">{label}</legend>
      {options.map((o) => (
        <button
          key={o.id}
          type="button"
          aria-pressed={o.id === value}
          className={o.id === value ? "on" : undefined}
          onClick={() => onChange(o.id)}
        >
          {o.label}
          {o.count === undefined ? null : <span className="tab-count">{o.count}</span>}
        </button>
      ))}
    </fieldset>
  );
}
