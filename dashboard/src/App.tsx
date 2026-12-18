import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertFeed } from "./components/AlertFeed";
import { Filters, allCategories, type FilterState } from "./components/Filters";
import { Legend } from "./components/Legend";
import { HOME, MapView, centreOn, type View } from "./components/MapView";
import { PlaceCard, probeAt, type Probe } from "./components/PlaceCard";
import { PlaceSearch } from "./components/PlaceSearch";
import type { Point } from "./geo";
import type { Place } from "./places";
import { StatusIndicator } from "./components/StatusIndicator";
import { SEVERITY_RANK, sortedAlerts, type LiveState } from "./store";
import type { Status } from "./stream";
import type { Sensor } from "./types";

export function Dashboard({ state, status }: { state: LiveState; status: Status }) {
  const [filters, setFilters] = useState<FilterState>(allCategories);
  const [selected, setSelected] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const [place, setPlace] = useState<Probe | null>(null);
  const [view, setView] = useState<View>(HOME);
  const [showLayer, setShowLayer] = useState(true);
  const [showSensors, setShowSensors] = useState(true);

  const choosePlace = useCallback((p: Place) => {
    const what = p.kind.charAt(0).toUpperCase() + p.kind.slice(1);
    const from = p.source === "openstreetmap" ? ", from OpenStreetMap" : "";
    setPlace({ name: p.name, note: `${what} in Tirana${from}`, lat: p.lat, lon: p.lon });
    setView(centreOn(p, p.kind === "neighbourhood" ? 2 : 3));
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
  const mode = dataMode(sensors);
  const measured = sensors.filter((x) => x.kind === "sensor").length;

  return (
    <div className="app">
      <header>
        <h1>AirMesh</h1>
        <span className={`data-mode mode-${mode.key}`} data-testid="data-mode">
          {mode.label}
        </span>
        <span className="counts">
          {measured} {measured === 1 ? "sensor" : "sensors"}, {alerts.length} alerts shown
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
      <footer>
        {mode.key === "simulated" ? (
          <>Simulated sensors placed over Tirana, not real measurements. </>
        ) : (
          <>
            Sensor data from{" "}
            <a href="https://sensor.community" target="_blank" rel="noopener noreferrer">
              Sensor.Community
            </a>{" "}
            (ODbL). Model data generated using Copernicus Atmosphere Monitoring Service information, via{" "}
            <a href="https://open-meteo.com" target="_blank" rel="noopener noreferrer">
              Open-Meteo.com
            </a>{" "}
            (CC BY 4.0).{" "}
          </>
        )}
        The pollution layer is estimated between sensors, as an indication only; the AQI is computed from the latest
        reading, not a 24-hour average.
      </footer>
    </div>
  );
}

/** Says plainly whether the map shows real or simulated data. */
export function dataMode(sensors: readonly Sensor[]): {
  key: "simulated" | "live" | "mixed" | "none";
  label: string;
} {
  const sim = sensors.some((s) => s.source === "simulated");
  const real = sensors.some((s) => s.source !== "simulated");
  if (sim && real) return { key: "mixed", label: "Mixed real and simulated data" };
  if (sim) return { key: "simulated", label: "Simulated data" };
  if (real) return { key: "live", label: "Live data for Tirana" };
  return { key: "none", label: "Waiting for data" };
}
