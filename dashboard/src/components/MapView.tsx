import {
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type PointerEvent as ReactPointerEvent,
} from "react";
import { COAST, DISTRICTS, LANDMARKS, PARKS, RIVER, ROADS, inSea } from "../city";
import { fieldPixels } from "../field";
import { H, W, toLat, toLon, toX, toY, type Point } from "../geo";
import { AQI_BAND, CATEGORY_LABEL, SEVERITY_LABEL } from "../labels";
import { CITY, type Alert, type Sensor } from "../types";

const RADIUS = { low: 10, moderate: 14, high: 18, severe: 24 } as const;
// The pollution layer is computed on a coarse grid and smoothed by the
// browser when the canvas is stretched over the map.
const GRID_COLS = 96;
const GRID_ROWS = 64;
const MIN_ZOOM = 1;
const MAX_ZOOM = 6;
const REDRAW_MS = 1000;

/** Pan and zoom: scale k, with the map's top-left corner at (x, y), in
 * fractions of the frame's size. */
export interface View {
  k: number;
  x: number;
  y: number;
}

export const HOME: View = { k: 1, x: 0, y: 0 };

function clamp(v: View): View {
  const k = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, v.k));
  return {
    k,
    x: Math.min(0, Math.max(1 - k, v.x)),
    y: Math.min(0, Math.max(1 - k, v.y)),
  };
}

/** Zoom to k keeping the point at frame fraction (fx, fy) still. */
export function zoomAt(v: View, k: number, fx: number, fy: number): View {
  const nk = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, k));
  const ux = (fx - v.x) / v.k;
  const uy = (fy - v.y) / v.k;
  return clamp({ k: nk, x: fx - ux * nk, y: fy - uy * nk });
}

/** A view zoomed in to k and centred on a point, as far as the edges allow. */
export function centreOn(p: Point, k: number): View {
  const ux = toX(p.lon) / W;
  const uy = toY(p.lat) / H;
  return clamp({ k, x: 0.5 - ux * k, y: 0.5 - uy * k });
}

const pts = (points: [number, number][]) =>
  points.map(([lat, lon]) => `${toX(lon).toFixed(1)},${toY(lat).toFixed(1)}`).join(" ");

const LAND = `${pts(COAST)} ${W},0 0,0`;
const SEA = `${pts(COAST)} ${W},${H} 0,${H}`;

/** The static base map: sea, land, parks, river and roads. */
function BaseMap() {
  return (
    <svg className="map-base" viewBox={`0 0 ${W} ${H}`} aria-hidden="true">
      <polygon points={SEA} className="sea" />
      <polygon points={LAND} className="land" />
      {PARKS.map((p) => (
        <polygon key={p.name} points={pts(p.points)} className="park" />
      ))}
      {ROADS.map((r) => (
        <polyline key={r.name} points={pts(r.points)} className={`road-casing${r.major ? " major" : ""}`} />
      ))}
      {ROADS.map((r) => (
        <polyline key={r.name} points={pts(r.points)} className={`road${r.major ? " major" : ""}`} />
      ))}
      <polyline points={pts(RIVER.points)} className="river" />
    </svg>
  );
}

/** Draws the estimated pollution over the city on a small canvas. */
function PollutionLayer({ sensors }: { sensors: Sensor[] }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const last = useRef(0);

  useEffect(() => {
    const draw = () => {
      last.current = Date.now();
      const ctx = canvas.current?.getContext("2d");
      if (!ctx) return;
      const lonStep = (CITY.maxLon - CITY.minLon) / GRID_COLS;
      const latStep = (CITY.maxLat - CITY.minLat) / GRID_ROWS;
      const px = fieldPixels(
        GRID_COLS,
        GRID_ROWS,
        (c, r) => ({ lon: CITY.minLon + (c + 0.5) * lonStep, lat: CITY.maxLat - (r + 0.5) * latStep }),
        sensors,
        inSea,
      );
      ctx.putImageData(new ImageData(px, GRID_COLS, GRID_ROWS), 0, 0);
    };
    const wait = Math.max(0, last.current + REDRAW_MS - Date.now());
    const t = setTimeout(draw, wait);
    return () => clearTimeout(t);
  }, [sensors]);

  return (
    <canvas
      ref={canvas}
      className="map-heat"
      width={GRID_COLS}
      height={GRID_ROWS}
      aria-hidden="true"
    />
  );
}

export function MapView({
  sensors,
  alerts,
  selected,
  onSelect,
  place,
  onProbe,
  view,
  onView,
  showLayer,
  showSensors,
}: {
  sensors: Sensor[];
  alerts: Alert[];
  selected: string | null;
  onSelect: (id: string) => void;
  /** The searched or clicked point, shown with a pin. */
  place: (Point & { name: string }) | null;
  onProbe: (p: Point) => void;
  view: View;
  onView: (v: View) => void;
  showLayer: boolean;
  showSensors: boolean;
}) {
  const frame = useRef<HTMLDivElement>(null);
  const overlay = useRef<SVGSVGElement>(null);
  const drag = useRef<{ x: number; y: number; view: View; moved: boolean } | null>(null);
  const viewRef = useRef(view);
  const [dragging, setDragging] = useState(false);

  useEffect(() => {
    viewRef.current = view;
  }, [view]);

  // Wheel zoom needs a non-passive listener to stop the page scrolling.
  useEffect(() => {
    const el = frame.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0) return;
      const v = viewRef.current;
      const k = v.k * (e.deltaY < 0 ? 1.25 : 0.8);
      onView(zoomAt(v, k, (e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [onView]);

  const onPointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    drag.current = { x: e.clientX, y: e.clientY, view, moved: false };
  };
  const onPointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    const d = drag.current;
    const el = frame.current;
    if (!d || !el) return;
    const dx = e.clientX - d.x;
    const dy = e.clientY - d.y;
    if (!d.moved && Math.hypot(dx, dy) < 4) return;
    if (!d.moved) {
      d.moved = true;
      setDragging(true);
      el.setPointerCapture?.(e.pointerId);
    }
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return;
    onView(clamp({ k: d.view.k, x: d.view.x + dx / r.width, y: d.view.y + dy / r.height }));
  };
  const onPointerUp = (e: ReactPointerEvent<HTMLDivElement>) => {
    const d = drag.current;
    drag.current = null;
    setDragging(false);
    if (!d || d.moved) return;
    if ((e.target as Element).closest?.(".alert-marker")) return;
    const r = overlay.current?.getBoundingClientRect();
    if (!r || r.width === 0 || r.height === 0) return;
    const sx = ((e.clientX - r.left) / r.width) * W;
    const sy = ((e.clientY - r.top) / r.height) * H;
    onProbe({ lat: toLat(sy), lon: toLon(sx) });
  };

  const zoomBy = (f: number) => onView(zoomAt(view, view.k * f, 0.5, 0.5));
  // Keep labels and markers a readable size as the map zooms.
  const s = 1 / Math.sqrt(view.k);

  return (
    <div className="map-wrap">
      <div
        ref={frame}
        className={`map-frame${dragging ? " dragging" : ""}`}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={() => {
          drag.current = null;
          setDragging(false);
        }}
      >
        <div
          className="map-stage"
          style={{ transform: `translate(${view.x * 100}%, ${view.y * 100}%) scale(${view.k})` }}
        >
          <BaseMap />
          {showLayer && <PollutionLayer sensors={sensors} />}
          <svg
            ref={overlay}
            className="map"
            viewBox={`0 0 ${W} ${H}`}
            role="img"
            aria-label="City map with estimated air pollution"
            style={{ "--s": s } as CSSProperties}
          >
            {DISTRICTS.flatMap((row, r) =>
              row.map((name, c) => (
                <text
                  key={name}
                  x={((c + 0.5) * W) / 3}
                  y={H - ((r + 0.5) * H) / 3}
                  className="district-name"
                  fontSize={22 * s}
                >
                  {name}
                </text>
              )),
            )}
            {LANDMARKS.map((l) => {
              // Labels near the east edge go to the left of their dot.
              const east = toX(l.lon) > W * 0.8;
              return (
                <g key={l.name} className="landmark">
                  <circle cx={toX(l.lon)} cy={toY(l.lat)} r={3 * s} />
                  <text
                    x={toX(l.lon) + (east ? -6 : 6) * s}
                    y={toY(l.lat) + 4 * s}
                    fontSize={12 * s}
                    textAnchor={east ? "end" : "start"}
                  >
                    {l.name}
                  </text>
                </g>
              );
            })}
            {showSensors &&
              sensors.map((x) => (
                <circle
                  key={x.sensor}
                  cx={toX(x.lon)}
                  cy={toY(x.lat)}
                  r={4 * s}
                  fill={AQI_BAND[x.category].color}
                  className="sensor"
                >
                  <title>{`${x.sensor}: AQI ${x.aqi} (${AQI_BAND[x.category].label}), PM2.5 ${x.pm25.toFixed(1)} µg/m³`}</title>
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
                <circle cx={toX(a.lon)} cy={toY(a.lat)} r={RADIUS[a.severity] * s} />
                <title>{`${a.title} (${CATEGORY_LABEL[a.category]}, ${SEVERITY_LABEL[a.severity]})`}</title>
              </g>
            ))}
            {place && (
              <g className="place-pin" transform={`translate(${toX(place.lon)} ${toY(place.lat)}) scale(${s})`}>
                <path d="M0 0 C -6 -10 -12 -16 -12 -24 A 12 12 0 1 1 12 -24 C 12 -16 6 -10 0 0 Z" />
                <circle cy={-24} r={4.5} className="pin-dot" />
              </g>
            )}
          </svg>
        </div>
        <div className="map-controls" onPointerDown={(e) => e.stopPropagation()}>
          <button type="button" aria-label="Zoom in" onClick={() => zoomBy(1.5)}>
            +
          </button>
          <button type="button" aria-label="Zoom out" onClick={() => zoomBy(1 / 1.5)}>
            −
          </button>
          <button type="button" aria-label="Show the whole city" onClick={() => onView(HOME)}>
            ⤢
          </button>
        </div>
      </div>
    </div>
  );
}
