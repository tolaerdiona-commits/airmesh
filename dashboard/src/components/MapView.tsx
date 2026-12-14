import { AQI_BAND, CATEGORY_LABEL, DISTRICTS, SEVERITY_LABEL } from "../labels";
import { CITY, type Alert, type Sensor } from "../types";

const W = 960;
const H = 640;
const x = (lon: number) => ((lon - CITY.minLon) / (CITY.maxLon - CITY.minLon)) * W;
const y = (lat: number) => H - ((lat - CITY.minLat) / (CITY.maxLat - CITY.minLat)) * H;
const RADIUS = { low: 10, moderate: 14, high: 18, severe: 24 } as const;

/** A plain SVG map of the synthetic city. No map tiles or outside requests. */
export function MapView({
  sensors,
  alerts,
  selected,
  onSelect,
}: {
  sensors: Sensor[];
  alerts: Alert[];
  selected: string | null;
  onSelect: (id: string) => void;
}) {
  return (
    <svg className="map" viewBox={`0 0 ${W} ${H}`} role="img" aria-label="City map">
      <rect width={W} height={H} className="map-bg" />
      {DISTRICTS.map((row, r) =>
        row.map((name, c) => (
          <g key={name}>
            <rect
              x={(c * W) / 3}
              y={H - ((r + 1) * H) / 3}
              width={W / 3}
              height={H / 3}
              className="district"
            />
            <text x={(c * W) / 3 + 12} y={H - ((r + 1) * H) / 3 + 24} className="district-name">
              {name}
            </text>
          </g>
        )),
      )}
      {sensors.map((s) => (
        <circle
          key={s.sensor}
          cx={x(s.lon)}
          cy={y(s.lat)}
          r={4}
          fill={AQI_BAND[s.category].color}
          className="sensor"
        >
          <title>{`${s.sensor}: AQI ${s.aqi} (${AQI_BAND[s.category].label}), PM2.5 ${s.pm25.toFixed(1)} µg/m³`}</title>
        </circle>
      ))}
      {alerts.map((a) => (
        <g
          key={a.id}
          className={`alert-marker sev-${a.severity}${a.status === "cleared" ? " cleared" : ""}${a.id === selected ? " selected" : ""}`}
          onClick={() => onSelect(a.id)}
          role="button"
          tabIndex={0}
          aria-label={a.title}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === " ") onSelect(a.id);
          }}
        >
          <circle cx={x(a.lon)} cy={y(a.lat)} r={RADIUS[a.severity]} />
          <title>{`${a.title} (${CATEGORY_LABEL[a.category]}, ${SEVERITY_LABEL[a.severity]})`}</title>
        </g>
      ))}
    </svg>
  );
}
