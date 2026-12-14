import { useEffect, useMemo, useState } from "react";
import { AlertFeed } from "./components/AlertFeed";
import { Filters, allCategories, type FilterState } from "./components/Filters";
import { Legend } from "./components/Legend";
import { MapView } from "./components/MapView";
import { StatusIndicator } from "./components/StatusIndicator";
import { SEVERITY_RANK, sortedAlerts, type LiveState } from "./store";
import type { Status } from "./stream";

export function Dashboard({ state, status }: { state: LiveState; status: Status }) {
  const [filters, setFilters] = useState<FilterState>(allCategories);
  const [selected, setSelected] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 15000);
    return () => clearInterval(t);
  }, []);

  const alerts = useMemo(
    () =>
      sortedAlerts(state.alerts).filter(
        (a) =>
          filters.categories.has(a.category) &&
          SEVERITY_RANK[a.severity] >= SEVERITY_RANK[filters.minSeverity] &&
          (filters.showCleared || a.status !== "cleared"),
      ),
    [state.alerts, filters],
  );
  const sensors = useMemo(() => [...state.sensors.values()], [state.sensors]);

  return (
    <div className="app">
      <header>
        <h1>AirMesh</h1>
        <span className="counts">
          {sensors.length} sensors, {alerts.length} alerts shown
        </span>
        <StatusIndicator status={status} />
      </header>
      <main>
        <section className="map-panel" aria-label="Map">
          <MapView sensors={sensors} alerts={alerts} selected={selected} onSelect={setSelected} />
          <Legend />
        </section>
        <aside>
          <Filters value={filters} onChange={setFilters} />
          <AlertFeed alerts={alerts} selected={selected} onSelect={setSelected} now={now} />
        </aside>
      </main>
      <footer>Synthetic data from a made-up city. AQI shown on the latest reading as an indication.</footer>
    </div>
  );
}
