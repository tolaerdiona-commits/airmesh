// Estimates air quality between sensors, for the map's pollution layer and
// for "what is the air like here". Inverse distance weighting over the
// measuring sensors within RADIUS_M. Where no sensor is that close, the CAMS
// model's values (kind "model", about 11 km cells) fill in, and the estimate
// says so. Where neither is near, there is no estimate.
import { distanceM, type Point } from "./geo";
import type { Sensor } from "./types";

export const RADIUS_M = 1500;
/** How far a model grid point's value is used. */
export const MODEL_RADIUS_M = 9000;
const POWER = 2;

export type Basis = "sensors" | "model";

export interface Estimate {
  aqi: number;
  pm25: number;
  /** Sensors or model points that went into the estimate. */
  used: number;
  basis: Basis;
  /** The nearest measuring sensor, if there is any. */
  nearest: { sensor: Sensor; distanceM: number } | null;
}

export interface Split {
  measured: Sensor[];
  model: Sensor[];
}

/** Separates measurements from model values. */
export function splitSensors(sensors: readonly Sensor[]): Split {
  const measured: Sensor[] = [];
  const model: Sensor[] = [];
  for (const s of sensors) (s.kind === "model" ? model : measured).push(s);
  return { measured, model };
}

function idw(p: Point, list: readonly Sensor[], radius: number) {
  let wSum = 0;
  let aqi = 0;
  let pm25 = 0;
  let used = 0;
  for (const s of list) {
    const d = distanceM(p, s);
    if (d > radius) continue;
    if (d < 1) return { aqi: s.aqi, pm25: s.pm25, used: 1 };
    const w = 1 / d ** POWER;
    wSum += w;
    aqi += w * s.aqi;
    pm25 += w * s.pm25;
    used++;
  }
  return used === 0 ? null : { aqi: Math.round(aqi / wSum), pm25: pm25 / wSum, used };
}

/** The estimate at a point from already split sensors, or null. */
export function estimateFrom(p: Point, split: Split): Estimate | null {
  let nearest: Estimate["nearest"] = null;
  for (const s of split.measured) {
    const d = distanceM(p, s);
    if (!nearest || d < nearest.distanceM) nearest = { sensor: s, distanceM: d };
  }
  const fromSensors = idw(p, split.measured, RADIUS_M);
  if (fromSensors) return { ...fromSensors, basis: "sensors", nearest };
  const fromModel = idw(p, split.model, MODEL_RADIUS_M);
  if (fromModel) return { ...fromModel, basis: "model", nearest };
  return null;
}

/** The estimated AQI and PM2.5 at a point, or null with nothing in range. */
export function estimateAt(p: Point, sensors: readonly Sensor[]): Estimate | null {
  return estimateFrom(p, splitSensors(sensors));
}

// EPA AQI band edges and colours; values in between blend smoothly.
const STOPS: readonly [[number, [number, number, number]], ...[number, [number, number, number]][]] = [
  [0, [0, 228, 0]],
  [50, [0, 228, 0]],
  [75, [255, 255, 0]],
  [100, [255, 255, 0]],
  [125, [255, 126, 0]],
  [150, [255, 126, 0]],
  [175, [255, 0, 0]],
  [200, [255, 0, 0]],
  [250, [143, 63, 151]],
  [300, [143, 63, 151]],
  [350, [126, 0, 35]],
];

/** The map colour for an AQI value, as [r, g, b]. */
export function aqiColor(aqi: number): [number, number, number] {
  let prev = STOPS[0];
  for (const stop of STOPS) {
    const [hi, c1] = stop;
    if (aqi <= hi) {
      const [lo, c0] = prev;
      const t = hi === lo ? 1 : (aqi - lo) / (hi - lo);
      const mix = (a: number, b: number) => Math.round(a + (b - a) * t);
      return [mix(c0[0], c1[0]), mix(c0[1], c1[1]), mix(c0[2], c1[2])];
    }
    prev = stop;
  }
  return prev[1];
}

/** The EPA band name for an AQI value. */
export function aqiBand(aqi: number) {
  if (aqi <= 50) return "good" as const;
  if (aqi <= 100) return "moderate" as const;
  if (aqi <= 150) return "unhealthy_sensitive" as const;
  if (aqi <= 200) return "unhealthy" as const;
  if (aqi <= 300) return "very_unhealthy" as const;
  return "hazardous" as const;
}

/**
 * RGBA pixels for a cols by rows grid over the map, north row first, for
 * drawing onto a canvas. Cells with nothing in range stay transparent, and
 * cells filled from the model are drawn fainter than those from sensors.
 * ``at(col, row)`` maps a cell to the point at its centre.
 */
export function fieldPixels(
  cols: number,
  rows: number,
  at: (col: number, row: number) => Point,
  sensors: readonly Sensor[],
): Uint8ClampedArray<ArrayBuffer> {
  const px = new Uint8ClampedArray(cols * rows * 4);
  const split = splitSensors(sensors);
  for (let r = 0; r < rows; r++) {
    for (let c = 0; c < cols; c++) {
      const e = estimateFrom(at(c, r), split);
      if (!e) continue;
      const [red, green, blue] = aqiColor(e.aqi);
      const i = (r * cols + c) * 4;
      px[i] = red;
      px[i + 1] = green;
      px[i + 2] = blue;
      // Cleaner air is drawn lighter so polluted areas stand out.
      const alpha = Math.min(0.6, 0.22 + e.aqi / 500);
      px[i + 3] = Math.round(255 * (e.basis === "model" ? alpha * 0.55 : alpha));
    }
  }
  return px;
}
