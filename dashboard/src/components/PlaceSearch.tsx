import { useId, useRef, useState } from "react";
import { findPlaces, searchOnline, type Place } from "../places";

type Online =
  | { state: "idle" }
  | { state: "loading"; query: string }
  | { state: "done"; query: string; places: Place[]; note?: string }
  | { state: "error"; query: string };

/**
 * A search box for places in Tirana. Typing shows matches from the built-in
 * list; pressing Enter (or choosing "Search OpenStreetMap") asks the gateway,
 * which looks the name up on OpenStreetMap. OpenStreetMap is never asked
 * while the user is still typing, as its search policy requires.
 */
export function PlaceSearch({ onChoose }: { onChoose: (p: Place) => void }) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [online, setOnline] = useState<Online>({ state: "idle" });
  const abort = useRef<AbortController | null>(null);
  const listId = useId();

  const q = query.trim();
  const showOnline = online.state !== "idle" && online.query === q;
  const results = showOnline && online.state === "done" ? online.places : findPlaces(query);
  const canSearch = q.length >= 2 && !showOnline;
  const count = results.length + (canSearch ? 1 : 0);
  const showList = open && q !== "";

  const choose = (p: Place) => {
    onChoose(p);
    setQuery(p.name);
    setOpen(false);
  };

  const search = () => {
    abort.current?.abort();
    const ctl = new AbortController();
    abort.current = ctl;
    setOnline({ state: "loading", query: q });
    setActive(0);
    setOpen(true);
    searchOnline(q, ctl.signal).then(
      (r) => {
        if (!ctl.signal.aborted) {
          setOnline({ state: "done", query: q, places: r.places, ...(r.note ? { note: r.note } : {}) });
        }
      },
      () => {
        if (!ctl.signal.aborted) setOnline({ state: "error", query: q });
      },
    );
  };

  const pick = (i: number) => {
    const p = results[i];
    if (p) choose(p);
    else if (canSearch) search();
  };

  return (
    <div className="place-search">
      <label htmlFor={`${listId}-input`}>Search a place in Tirana</label>
      <input
        id={`${listId}-input`}
        type="search"
        role="combobox"
        aria-expanded={showList}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-activedescendant={showList && active < count ? `${listId}-${active}` : undefined}
        autoComplete="off"
        maxLength={60}
        placeholder="e.g. Skanderbeg Square, Rruga e Kavajës"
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
            setActive((i) => Math.min(count - 1, i + 1));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setActive((i) => Math.max(0, i - 1));
          } else if (e.key === "Enter") {
            if (q === "") return;
            e.preventDefault();
            // Enter with no list match searches OpenStreetMap.
            pick(results.length === 0 ? results.length : active);
          } else if (e.key === "Escape") {
            setOpen(false);
          }
        }}
      />
      {showList && (
        <ul id={listId} role="listbox" aria-label="Places" className="place-results">
          {showOnline && online.state === "loading" && <li className="empty">Searching OpenStreetMap…</li>}
          {showOnline && online.state === "error" && (
            <li className="empty">The place search did not answer. Try again in a moment.</li>
          )}
          {showOnline && online.state === "done" && results.length === 0 && (
            <li className="empty">No place by that name in Tirana</li>
          )}
          {results.map((p, i) => (
            <li
              key={`${p.source}-${p.name}-${p.lat}`}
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
              <span className="place-kind">{p.kind}</span>
            </li>
          ))}
          {canSearch && (
            <li
              id={`${listId}-${results.length}`}
              role="option"
              aria-selected={active === results.length}
              className={`search-online${active === results.length ? " active" : ""}`}
              onMouseDown={(e) => {
                e.preventDefault();
                search();
              }}
            >
              <span>Search OpenStreetMap for “{q}”</span>
              <span className="place-kind">Enter</span>
            </li>
          )}
          {showOnline && online.state === "done" && online.note && <li className="empty note">{online.note}</li>}
        </ul>
      )}
    </div>
  );
}
