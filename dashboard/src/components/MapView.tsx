import {
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type PointerEvent as ReactPointerEvent,
} from "react";
import { tileUrl } from "../config";
import { fieldPixels } from "../field";
import { H, W, latOfTile, lonOfTile, tileX, tileY, toLat, toLon, toX, toY, type Point } from "../geo";
import { AQI_BAND, CATEGORY_LABEL, SEVERITY_LABEL, SOURCE_LABEL } from "../labels";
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

// Tile zoom for the whole area at k = 1: one OpenStreetMap tile is about
// 230 of the map's 960 units across, so the area is four to five tiles wide.
const BASE_TILE_ZOOM = 13;
const MAX_TILE_ZOOM = 17;

interface Tile {
  key: string;
  src: string;
  left: number;
  top: number;
  width: number;
  height: number;
}

/** The tiles at zoom z that cover map units [x0, x1] by [y0, y1]. */
export function tilesFor(base: string, z: number, x0: number, x1: number, y0: number, y1: number): Tile[] {
  const tx0 = Math.floor(tileX(toLon(Math.max(0, x0)), z));
  const tx1 = Math.floor(tileX(toLon(Math.min(W, x1)), z));
  const ty0 = Math.floor(tileY(toLat(Math.max(0, y0)), z));
  const ty1 = Math.floor(tileY(toLat(Math.min(H, y1)), z));
  const out: Tile[] = [];
  for (let ty = ty0; ty <= ty1; ty++) {
    for (let tx = tx0; tx <= tx1; tx++) {
      const left = toX(lonOfTile(tx, z));
      const top = toY(latOfTile(ty, z));
      out.push({
        key: `${z}/${tx}/${ty}`,
        src: `${base}/${z}/${tx}/${ty}.png`,
        left: (left / W) * 100,
        top: (top / H) * 100,
        width: ((toX(lonOfTile(tx + 1, z)) - left) / W) * 100,
        height: ((toY(latOfTile(ty + 1, z)) - top) / H) * 100,
      });
    }
  }
  return out;
}

/** OpenStreetMap tiles under the map: the whole area at the base zoom, and
 * sharper tiles for just the visible part when zoomed in. Only tiles in
 * view are fetched, as the tile usage policy asks. */
function BaseTiles({ view }: { view: View }) {
  const base = tileUrl();
  if (!base) return null;
  const z = Math.min(MAX_TILE_ZOOM, BASE_TILE_ZOOM + Math.round(Math.log2(view.k)));
  const tiles = tilesFor(base, BASE_TILE_ZOOM, 0, W, 0, H);
  if (z > BASE_TILE_ZOOM) {
    const x0 = (-view.x / view.k) * W;
    const y0 = (-view.y / view.k) * H;
    tiles.push(...tilesFor(base, z, x0, x0 + W / view.k, y0, y0 + H / view.k));
  }
  return (
    <div className="map-tiles" aria-hidden="true">
      {tiles.map((t) => (
        <img
          key={t.key}
          src={t.src}
          alt=""
          draggable={false}
          decoding="async"
          // The page sends no referrer anywhere else; the tile server asks
          // for one, so tiles send the page's origin only.
          referrerPolicy="strict-origin-when-cross-origin"
          onError={(e) => {
            e.currentTarget.hidden = true;
          }}
          style={{ left: `${t.left}%`, top: `${t.top}%`, width: `${t.width}%`, height: `${t.height}%` }}
        />
      ))}
    </div>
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
      // Rows follow the map's Mercator y, so each cell sits under its pixels.
      const px = fieldPixels(
        GRID_COLS,
        GRID_ROWS,
        (c, r) => ({ lon: CITY.minLon + (c + 0.5) * lonStep, lat: toLat(((r + 0.5) * H) / GRID_ROWS) }),
        sensors,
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

  // Pointers currently down, for drag (one) and pinch zoom (two).
  const pointers = useRef(new Map<number, { x: number; y: number }>());
  const pinch = useRef<{ dist: number; midX: number; midY: number; view: View } | null>(null);

  const pinchState = () => {
    const [a, b] = [...pointers.current.values()];
    if (!a || !b) return null;
    return { dist: Math.hypot(b.x - a.x, b.y - a.y), midX: (a.x + b.x) / 2, midY: (a.y + b.y) / 2 };
  };

  const onPointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.pointerType === "mouse" && e.button !== 0) return;
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pointers.current.size === 2) {
      // A second finger: switch from dragging to pinching.
      const p = pinchState();
      drag.current = null;
      if (p && p.dist > 0) pinch.current = { ...p, view };
      frame.current?.setPointerCapture?.(e.pointerId);
      return;
    }
    if (pointers.current.size === 1) drag.current = { x: e.clientX, y: e.clientY, view, moved: false };
  };
  const onPointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    const el = frame.current;
    if (pointers.current.has(e.pointerId)) pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const pz = pinch.current;
    if (pz && el) {
      const p = pinchState();
      const r = el.getBoundingClientRect();
      if (!p || r.width === 0 || r.height === 0) return;
      const fx = (p.midX - r.left) / r.width;
      const fy = (p.midY - r.top) / r.height;
      const zoomed = zoomAt(pz.view, pz.view.k * (p.dist / pz.dist), (pz.midX - r.left) / r.width, (pz.midY - r.top) / r.height);
      onView(clamp({ k: zoomed.k, x: zoomed.x + fx - (pz.midX - r.left) / r.width, y: zoomed.y + fy - (pz.midY - r.top) / r.height }));
      return;
    }
    const d = drag.current;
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
  const endPointer = (e: ReactPointerEvent<HTMLDivElement>) => {
    pointers.current.delete(e.pointerId);
    if (pinch.current) {
      // After a pinch, wait for every finger to lift; never probe.
      if (pointers.current.size === 0) pinch.current = null;
      drag.current = null;
      setDragging(false);
      return false;
    }
    return true;
  };
  const onPointerUp = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!endPointer(e)) return;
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
        onPointerCancel={(e) => {
          endPointer(e);
          drag.current = null;
          setDragging(false);
        }}
      >
        <div
          className="map-stage"
          style={{ transform: `translate(${view.x * 100}%, ${view.y * 100}%) scale(${view.k})` }}
        >
          <BaseTiles view={view} />
          {showLayer && <PollutionLayer sensors={sensors} />}
          <svg
            ref={overlay}
            className="map"
            viewBox={`0 0 ${W} ${H}`}
            role="img"
            aria-label="Map of Tirana with estimated air pollution"
            style={{ "--s": s } as CSSProperties}
          >
            {showSensors &&
              sensors.map((x) =>
                x.kind === "model" ? (
                  <rect
                    key={x.sensor}
                    x={toX(x.lon) - 5 * s}
                    y={toY(x.lat) - 5 * s}
                    width={10 * s}
                    height={10 * s}
                    fill={AQI_BAND[x.category].color}
                    className="model-point"
                  >
                    <title>{`Model estimate for this area (${SOURCE_LABEL[x.source]}): AQI ${x.aqi}, PM2.5 ${x.pm25.toFixed(1)} µg/m³`}</title>
                  </rect>
                ) : (
                  <circle
                    key={x.sensor}
                    cx={toX(x.lon)}
                    cy={toY(x.lat)}
                    r={4.5 * s}
                    fill={AQI_BAND[x.category].color}
                    className={`sensor source-${x.source === "simulated" ? "simulated" : "real"}`}
                  >
                    <title>{`${x.sensor} (${SOURCE_LABEL[x.source]}): AQI ${x.aqi} (${AQI_BAND[x.category].label}), PM2.5 ${x.pm25.toFixed(1)} µg/m³`}</title>
                  </circle>
                ),
              )}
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
        {tileUrl() && (
          <p className="map-attribution" onPointerDown={(e) => e.stopPropagation()}>
            ©{" "}
            <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener noreferrer">
              OpenStreetMap contributors
            </a>
          </p>
        )}
        <div className="map-controls" onPointerDown={(e) => e.stopPropagation()}>
          <button type="button" aria-label="Zoom in" onClick={() => zoomBy(1.5)}>
            +
          </button>
          <button type="button" aria-label="Zoom out" onClick={() => zoomBy(1 / 1.5)}>
            −
          </button>
          <button type="button" aria-label="Show all of Tirana" onClick={() => onView(HOME)}>
            ⤢
          </button>
        </div>
      </div>
    </div>
  );
}
