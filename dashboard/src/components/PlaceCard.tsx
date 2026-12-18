import { MODEL_RADIUS_M, RADIUS_M, aqiBand, estimateAt } from "../field";
import { distanceM, formatDistance, type Point } from "../geo";
import { AQI_BAND, SOURCE_LABEL } from "../labels";
import { describePoint } from "../places";
import type { Alert, Sensor } from "../types";

const NEARBY_M = 1000;

export interface Probe extends Point {
  name: string;
  /** The line under the name: what the place is, or where a point is. */
  note: string;
}

/** What the air is like at a searched place or a point clicked on the map. */
export function PlaceCard({
  place,
  sensors,
  alerts,
  onSelectAlert,
  onClose,
}: {
  place: Probe;
  sensors: Sensor[];
  alerts: Alert[];
  onSelectAlert: (id: string) => void;
  onClose: () => void;
}) {
  const est = estimateAt(place, sensors);
  const band = est ? aqiBand(est.aqi) : null;
  const nearby = alerts
    .filter((a) => a.status !== "cleared" && distanceM(place, a) <= NEARBY_M)
    .slice(0, 5);

  return (
    <section className="place-card" aria-label={`Air at ${place.name}`}>
      <div className="place-head">
        <div>
          <h2>{place.name}</h2>
          <p className="place-note">{place.note}</p>
        </div>
        <button type="button" className="close" aria-label="Close" onClick={onClose}>
          ×
        </button>
      </div>
      {est && band ? (
        <>
          <p className="place-aqi">
            <span className="swatch big" style={{ background: AQI_BAND[band].color }} aria-hidden="true" />
            <span>
              Estimated AQI <strong data-testid="place-aqi">{est.aqi}</strong>, {AQI_BAND[band].label}
            </span>
          </p>
          <p className="place-detail">PM2.5 about {est.pm25.toFixed(1)} µg/m³</p>
          {est.nearest && (
            <p className="place-detail">
              Nearest sensor {est.nearest.sensor.sensor} ({SOURCE_LABEL[est.nearest.sensor.source]}),{" "}
              {formatDistance(est.nearest.distanceM)} away, reads AQI {est.nearest.sensor.aqi}
            </p>
          )}
          <p className="place-source" data-testid="place-basis">
            {est.basis === "sensors"
              ? `Estimated from ${est.used} ${sensorWord(est.used, sensors)} within ${formatDistance(RADIUS_M)}.`
              : `No sensor within ${formatDistance(RADIUS_M)}, so this is the CAMS model's estimate for the area (about 11 km cells, via Open-Meteo), not a measurement.`}
          </p>
        </>
      ) : (
        <p className="place-detail">
          No sensor within {formatDistance(RADIUS_M)} and no model value within{" "}
          {formatDistance(MODEL_RADIUS_M)}, so no estimate.
        </p>
      )}
      {nearby.length > 0 && (
        <div className="place-alerts">
          <h3>Active alerts within {formatDistance(NEARBY_M)}</h3>
          <ul>
            {nearby.map((a) => (
              <li key={a.id}>
                <button type="button" className="link" onClick={() => onSelectAlert(a.id)}>
                  {a.title}
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}

/** "simulated sensors" when every measuring sensor is simulated. */
function sensorWord(n: number, sensors: readonly Sensor[]): string {
  const simulated = sensors.some((s) => s.kind === "sensor" && s.source === "simulated");
  const noun = n === 1 ? "sensor" : "sensors";
  return simulated ? `simulated ${noun}` : noun;
}

/** The card heading for a point clicked on the map. */
export function probeAt(p: Point): Probe {
  return { ...p, name: "Point on the map", note: describePoint(p) };
}
