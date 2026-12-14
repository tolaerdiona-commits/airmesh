import { useCallback, useEffect, useMemo, useState } from "react";
import type { Place } from "./city";
import { AlertFeed } from "./components/AlertFeed";
import { Filters, allCategories, type FilterState } from "./components/Filters";
import { Legend } from "./components/Legend";
import { HOME, MapView, centreOn, type View } from "./components/MapView";
import { PlaceCard, probeAt, type Probe } from "./components/PlaceCard";
import { PlaceSearch } from "./components/PlaceSearch";
import type { Point } from "./geo";
import { StatusIndicator } from "./components/StatusIndicator";
import { SEVERITY_RANK, sortedAlerts, type LiveState } from "./store";
import type { Status } from "./stream";

export function Dashboard({ state, status }: { state: LiveState; status: Status }) {
  const [filters, setFilters] = useState<FilterState>(allCategories);
  const [selected, setSelected] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const [place, setPlace] = useState<Probe | null>(null);
  const [view, setView] = useState<View>(HOME);
  const [showLayer, setShowLayer] = useState(true);
  const [showSensors, setShowSensors] = useState(true);

  const choosePlace = useCallback((p: Place) => {
    const note = p.kind === "district" ? "District" : `${p.kind === "street" ? "Street" : "Place"} in ${p.note}`;
    setPlace({ name: p.name, note, lat: p.lat, lon: p.lon });
    setView(centreOn(p, p.kind === "district" ? 2 : 2.5));
  }, []);
  const probe = useCallback((p: Point) => setPlace(probeAt(p)), []);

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
          <div className="map-toolbar">
            <PlaceSearch onChoose={choosePlace} />
            <label>
              <input type="checkbox" checked={showLayer} onChange={(e) => setShowLayer(e.target.checked)} />
              Pollution layer
            </label>
            <label>
              <input
                type="checkbox"
                checked={showSensors}
                onChange={(e) => setShowSensors(e.target.checked)}
              />
              Sensors
            </label>
          </div>
          <MapView
            sensors={sensors}
            alerts={alerts}
            selected={selected}
            onSelect={setSelected}
            place={place}
            onProbe={probe}
            view={view}
            onView={setView}
            showLayer={showLayer}
            showSensors={showSensors}
          />
          <Legend />
          <p className="map-hint">
            Drag to move, scroll or use the buttons to zoom, and click anywhere to see the air there.
          </p>
        </section>
        <aside>
          {place && (
            <PlaceCard
              place={place}
              sensors={sensors}
              alerts={alerts}
              onSelectAlert={setSelected}
              onClose={() => setPlace(null)}
            />
          )}
          <Filters value={filters} onChange={setFilters} />
          <AlertFeed alerts={alerts} selected={selected} onSelect={setSelected} now={now} />
        </aside>
      </main>
      <footer>Simulated sensors in a made-up city. The pollution layer is estimated between sensors, as an
        indication only.</footer>
    </div>
  );
}
