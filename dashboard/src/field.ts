// Estimates air quality between sensors, for the map's pollution layer and
// for "what is the air like here". Inverse distance weighting over the
// sensors within RADIUS_M: a simple, honest estimate that never invents a
// value where no sensor is near.
import { distanceM, type Point } from "./geo";
import type { Sensor } from "./types";

export const RADIUS_M = 1500;
const POWER = 2;

export interface Estimate {
  aqi: number;
  pm25: number;
  /** Sensors that went into the estimate. */
  used: number;
  nearest: { sensor: Sensor; distanceM: number };
}

/** The estimated AQI and PM2.5 at a point, or null with no sensor in range. */
export function estimateAt(p: Point, sensors: readonly Sensor[]): Estimate | null {
  let wSum = 0;
  let aqi = 0;
  let pm25 = 0;
  let used = 0;
  let nearest: Estimate["nearest"] | null = null;
  for (const s of sensors) {
    const d = distanceM(p, s);
    if (!nearest || d < nearest.distanceM) nearest = { sensor: s, distanceM: d };
    if (d > RADIUS_M) continue;
    if (d < 1) return { aqi: s.aqi, pm25: s.pm25, used: 1, nearest: { sensor: s, distanceM: d } };
    const w = 1 / d ** POWER;
    wSum += w;
    aqi += w * s.aqi;
    pm25 += w * s.pm25;
    used++;
  }
  if (used === 0 || !nearest) return null;
  return { aqi: Math.round(aqi / wSum), pm25: pm25 / wSum, used, nearest };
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
 * RGBA pixels for a cols by rows grid over the city, north row first, for
 * drawing onto a canvas. Cells with no sensor in range stay transparent.
 * ``at(col, row)`` maps a cell to the point at its centre.
 */
export function fieldPixels(
  cols: number,
  rows: number,
  at: (col: number, row: number) => Point,
  sensors: readonly Sensor[],
  skip: (p: Point) => boolean = () => false,
): Uint8ClampedArray<ArrayBuffer> {
  const px = new Uint8ClampedArray(cols * rows * 4);
  for (let r = 0; r < rows; r++) {
    for (let c = 0; c < cols; c++) {
      const p = at(c, r);
      if (skip(p)) continue;
      const e = estimateAt(p, sensors);
      if (!e) continue;
      const [red, green, blue] = aqiColor(e.aqi);
      const i = (r * cols + c) * 4;
      px[i] = red;
      px[i + 1] = green;
      px[i + 2] = blue;
      // Cleaner air is drawn lighter so polluted areas stand out.
      px[i + 3] = Math.round(255 * Math.min(0.7, 0.28 + e.aqi / 500));
    }
  }
  return px;
}
