import { aqiBand } from "../field";
import { AQI_BAND } from "../labels";
import type { AqiBand, Sensor } from "../types";

// Plain-language advice for each band, following the wording of the US EPA's
// AQI guidance (airnow.gov) in short form.
const ADVICE: Record<AqiBand, string> = {
  good: "A good day to be outside.",
  moderate: "Fine for most people. If you are unusually sensitive to air pollution, take it easier outdoors.",
  unhealthy_sensitive: "People with heart or lung conditions, older adults and children should take it easier outdoors.",
  unhealthy: "Everyone should cut down on long or hard activity outdoors.",
  very_unhealthy: "Everyone should avoid long or hard activity outdoors.",
  hazardous: "Everyone should stay indoors and keep activity low.",
};

function median(xs: number[]): number {
  const s = [...xs].sort((a, b) => a - b);
  const mid = Math.floor(s.length / 2);
  return s.length % 2 ? (s[mid] ?? 0) : Math.round(((s[mid - 1] ?? 0) + (s[mid] ?? 0)) / 2);
}

/** A friendly summary of the air across the city right now. */
export function AirNow({ sensors }: { sensors: readonly Sensor[] }) {
  const measured = sensors.filter((s) => s.kind === "sensor");
  const basis = measured.length > 0 ? measured : sensors;
  if (basis.length === 0) {
    return (
      <section className="air-now waiting" aria-label="Air in Tirana now">
        <p className="air-now-label">Air in Tirana now</p>
        <p className="air-now-advice">Waiting for the first readings…</p>
      </section>
    );
  }
  const aqi = median(basis.map((s) => s.aqi));
  const band = aqiBand(aqi);
  const simulated = measured.some((s) => s.source === "simulated");
  const from =
    measured.length > 0
      ? `Middle value of ${measured.length} ${simulated ? "simulated " : ""}${measured.length === 1 ? "sensor" : "sensors"}`
      : "From the CAMS model, as no sensor is reporting";
  return (
    <section className={`air-now band-${band}`} aria-label="Air in Tirana now">
      <p className="air-now-label">Air in Tirana now</p>
      <div className="air-now-main">
        <span className="air-now-aqi" data-testid="city-aqi" style={{ background: AQI_BAND[band].color }}>
          {aqi}
        </span>
        <div>
          <p className="air-now-band">{AQI_BAND[band].label}</p>
          <p className="air-now-advice">{ADVICE[band]}</p>
        </div>
      </div>
      <p className="air-now-from">{from}. US AQI from PM2.5.</p>
    </section>
  );
}
