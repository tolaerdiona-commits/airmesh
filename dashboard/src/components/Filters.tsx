import { CATEGORY_LABEL, SEVERITY_LABEL } from "../labels";
import { CATEGORIES, SEVERITIES, type Category, type Severity } from "../types";

export interface FilterState {
  categories: ReadonlySet<Category>;
  minSeverity: Severity;
  showCleared: boolean;
}

export const allCategories: FilterState = {
  categories: new Set(CATEGORIES),
  minSeverity: "low",
  showCleared: false,
};

export function Filters({
  value,
  onChange,
}: {
  value: FilterState;
  onChange: (f: FilterState) => void;
}) {
  const toggle = (c: Category) => {
    const next = new Set(value.categories);
    if (next.has(c)) next.delete(c);
    else next.add(c);
    onChange({ ...value, categories: next });
  };
  return (
    <fieldset className="filters">
      <legend>Filters</legend>
      <div className="chips">
        {CATEGORIES.map((c) => (
          <label key={c} className="chip">
            <input type="checkbox" checked={value.categories.has(c)} onChange={() => toggle(c)} />
            {CATEGORY_LABEL[c]}
          </label>
        ))}
      </div>
      <label className="severity">
        Minimum severity{" "}
        <select
          value={value.minSeverity}
          onChange={(e) => {
            const v = SEVERITIES.find((s) => s === e.target.value);
            if (v) onChange({ ...value, minSeverity: v });
          }}
        >
          {SEVERITIES.map((s) => (
            <option key={s} value={s}>
              {SEVERITY_LABEL[s]}
            </option>
          ))}
        </select>
      </label>
      <label className="show-cleared">
        <input
          type="checkbox"
          checked={value.showCleared}
          onChange={() => onChange({ ...value, showCleared: !value.showCleared })}
        />
        Show cleared alerts
      </label>
    </fieldset>
  );
}
