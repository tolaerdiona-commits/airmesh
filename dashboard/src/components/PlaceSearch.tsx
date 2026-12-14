import { useId, useState } from "react";
import { findPlaces, type Place } from "../city";

const KIND_LABEL = { district: "District", landmark: "Place", street: "Street" } as const;

/** A search box over the city's districts, places and streets. */
export function PlaceSearch({ onChoose }: { onChoose: (p: Place) => void }) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const listId = useId();
  const results = findPlaces(query);
  const showList = open && query.trim() !== "";

  const choose = (p: Place) => {
    onChoose(p);
    setQuery(p.name);
    setOpen(false);
  };

  return (
    <div className="place-search">
      <label htmlFor={`${listId}-input`}>Search a place</label>
      <input
        id={`${listId}-input`}
        type="search"
        role="combobox"
        aria-expanded={showList}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-activedescendant={showList && results[active] ? `${listId}-${active}` : undefined}
        autoComplete="off"
        maxLength={60}
        placeholder="e.g. Old Mill, Harbour Road"
        value={query}
        onChange={(e) => {
          setQuery(e.target.value);
          setActive(0);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setOpen(true);
            setActive((i) => Math.min(results.length - 1, i + 1));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setActive((i) => Math.max(0, i - 1));
          } else if (e.key === "Enter") {
            const p = results[active];
            if (p) {
              e.preventDefault();
              choose(p);
            }
          } else if (e.key === "Escape") {
            setOpen(false);
          }
        }}
      />
      {showList && (
        <ul id={listId} role="listbox" aria-label="Places" className="place-results">
          {results.length === 0 && <li className="empty">No place by that name in this city</li>}
          {results.map((p, i) => (
            <li
              key={`${p.kind}-${p.name}`}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === active}
              className={i === active ? "active" : undefined}
              // Choose on mousedown, before the input's blur closes the list.
              onMouseDown={(e) => {
                e.preventDefault();
                choose(p);
              }}
            >
              <span>{p.name}</span>
              <span className="place-kind">
                {KIND_LABEL[p.kind]}
                {p.kind !== "district" ? `, ${p.note}` : ""}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
