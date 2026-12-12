import type { Status } from "../stream";

const TEXT: Record<Status, string> = {
  connecting: "Connecting",
  live: "Live",
  reconnecting: "Reconnecting",
  closed: "Disconnected",
};

export function StatusIndicator({ status }: { status: Status }) {
  return (
    <div className={`status status-${status}`} role="status" aria-live="polite">
      <span className="dot" aria-hidden="true" />
      {TEXT[status]}
    </div>
  );
}
