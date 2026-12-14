import { CATEGORY_LABEL, SEVERITY_LABEL, timeAgo } from "../labels";
import type { Alert } from "../types";

// Titles and summaries can quote resident reports. They are rendered as React
// text, which escapes them; never as HTML.
export function AlertFeed({
  alerts,
  selected,
  onSelect,
  now,
}: {
  alerts: Alert[];
  selected: string | null;
  onSelect: (id: string) => void;
  now: number;
}) {
  if (alerts.length === 0) {
    return <p className="empty">No alerts match the filters.</p>;
  }
  return (
    <ol className="feed" aria-label="Alerts">
      {alerts.map((a) => (
        <li
          key={a.id}
          className={`card sev-${a.severity}${a.status === "cleared" ? " cleared" : ""}${a.id === selected ? " selected" : ""}`}
        >
          <button type="button" onClick={() => onSelect(a.id)} aria-pressed={a.id === selected}>
            <span className="card-title">{a.title}</span>
            <span className="meta">
              <span className="badge">{SEVERITY_LABEL[a.severity]}</span>
              {a.status === "cleared" && <span className="badge cleared-badge">Cleared</span>}
              <span>{CATEGORY_LABEL[a.category]}</span>
              {a.aqi > 0 && <span>AQI {a.aqi}</span>}
              <span>{timeAgo(a.updated, now)}</span>
            </span>
            <span className="summary">{a.summary}</span>
          </button>
        </li>
      ))}
    </ol>
  );
}
