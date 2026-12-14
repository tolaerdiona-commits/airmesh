// The made-up city the simulated sensors sit in: its coast, river, parks,
// roads and named places. Everything here is invented; the coordinates are
// open sea near 0°N 0°E. District names and their 3 by 3 grid match the AI
// service (services/ai/src/airmesh_ai/geo.py), which names alerts by them.
import type { Point } from "./geo";
import { CITY } from "./types";

export type PlaceKind = "district" | "landmark" | "street";

export interface Place extends Point {
  name: string;
  kind: PlaceKind;
  /** A short line shown under the name, e.g. the district a landmark is in. */
  note: string;
}

export interface Line {
  name: string;
  points: [number, number][]; // [lat, lon]
  major?: boolean;
}

export interface Area {
  name: string;
  points: [number, number][]; // [lat, lon]
}

export const DISTRICTS = [
  ["West Docks", "Harbour Gate", "East Quay"],
  ["Mill Quarter", "Old Town", "Market Hill"],
  ["Northfield", "University", "Ridge Park"],
] as const;

const ROW = (CITY.maxLat - CITY.minLat) / 3;
const COL = (CITY.maxLon - CITY.minLon) / 3;

/** The district a point is in, from the same grid the AI service uses. */
export function districtOf(p: Point): string {
  const r = Math.min(2, Math.max(0, Math.floor((p.lat - CITY.minLat) / ROW)));
  const c = Math.min(2, Math.max(0, Math.floor((p.lon - CITY.minLon) / COL)));
  return DISTRICTS[r]?.[c] ?? "Old Town";
}

/** The coast, west to east. The sea is south of it. */
export const COAST: [number, number][] = [
  [0.0125, 0.01],
  [0.0119, 0.02],
  [0.0121, 0.03],
  [0.0115, 0.045],
  [0.012, 0.06],
  [0.0116, 0.07],
  [0.0122, 0.085],
  [0.0117, 0.1],
  [0.0121, 0.115],
  [0.0124, 0.13],
];

export const RIVER: Line = {
  name: "River Ash",
  points: [
    [0.09, 0.06],
    [0.08, 0.064],
    [0.07, 0.061],
    [0.06, 0.066],
    [0.05, 0.064],
    [0.04, 0.069],
    [0.03, 0.072],
    [0.02, 0.073],
    [0.0117, 0.075],
  ],
};

export const PARKS: Area[] = [
  {
    name: "Ridge Park",
    points: [
      [0.086, 0.104],
      [0.087, 0.118],
      [0.082, 0.125],
      [0.073, 0.122],
      [0.072, 0.108],
      [0.078, 0.102],
    ],
  },
  {
    name: "University Green",
    points: [
      [0.082, 0.067],
      [0.082, 0.077],
      [0.074, 0.078],
      [0.073, 0.068],
    ],
  },
  {
    name: "Millpond Park",
    points: [
      [0.062, 0.018],
      [0.063, 0.03],
      [0.056, 0.031],
      [0.055, 0.02],
    ],
  },
];

// Street names match the ones in the synthetic resident reports.
export const ROADS: Line[] = [
  { name: "Harbour Road", major: true, points: [[0.016, 0.012], [0.0165, 0.05], [0.0158, 0.09], [0.0165, 0.128]] },
  {
    name: "Ring Road",
    major: true,
    points: [
      [0.035, 0.04],
      [0.068, 0.042],
      [0.07, 0.07],
      [0.067, 0.1],
      [0.034, 0.098],
      [0.032, 0.07],
      [0.035, 0.04],
    ],
  },
  { name: "Station Street", major: true, points: [[0.016, 0.078], [0.045, 0.078], [0.07, 0.07], [0.088, 0.072]] },
  { name: "Mill Lane", points: [[0.05, 0.012], [0.05, 0.04], [0.051, 0.062]] },
  { name: "Elm Avenue", points: [[0.078, 0.012], [0.077, 0.04], [0.078, 0.06]] },
  { name: "Quay Street", points: [[0.016, 0.112], [0.03, 0.113], [0.045, 0.111]] },
  { name: "Bridge Street", points: [[0.055, 0.056], [0.054, 0.07], [0.052, 0.09]] },
  { name: "Park Row", points: [[0.07, 0.095], [0.071, 0.11], [0.07, 0.128]] },
  { name: "Ridge Road", points: [[0.084, 0.09], [0.084, 0.11], [0.083, 0.128]] },
  { name: "Dock Road", points: [[0.016, 0.03], [0.035, 0.03], [0.05, 0.032]] },
];

export const LANDMARKS: Place[] = [
  { name: "Old Mill", kind: "landmark", lat: 0.05, lon: 0.04, note: "Mill Quarter" },
  { name: "Steelworks", kind: "landmark", lat: 0.032, lon: 0.052, note: "Harbour Gate" },
  { name: "Container Terminal", kind: "landmark", lat: 0.02, lon: 0.03, note: "West Docks" },
  { name: "Harbour", kind: "landmark", lat: 0.018, lon: 0.066, note: "Harbour Gate" },
  { name: "Ferry Terminal", kind: "landmark", lat: 0.019, lon: 0.116, note: "East Quay" },
  { name: "Church Square", kind: "landmark", lat: 0.052, lon: 0.07, note: "Old Town" },
  { name: "Central Station", kind: "landmark", lat: 0.045, lon: 0.079, note: "Old Town" },
  { name: "Central Market", kind: "landmark", lat: 0.05, lon: 0.11, note: "Market Hill" },
  { name: "University Campus", kind: "landmark", lat: 0.077, lon: 0.072, note: "University" },
  { name: "Northfield School", kind: "landmark", lat: 0.075, lon: 0.03, note: "Northfield" },
  { name: "Ridge Park Building Site", kind: "landmark", lat: 0.082, lon: 0.118, note: "Ridge Park" },
  { name: "Millpond Park", kind: "landmark", lat: 0.059, lon: 0.025, note: "Mill Quarter" },
];

/** Each pair of neighbouring points along a line. */
function pairs(points: [number, number][]): [[number, number], [number, number]][] {
  const out: [[number, number], [number, number]][] = [];
  points.forEach((b, i) => {
    const a = points[i - 1];
    if (a) out.push([a, b]);
  });
  return out;
}

function middle(points: [number, number][]): [number, number] {
  // The point halfway along the line, measured in degrees (fine at this scale).
  const segs = pairs(points);
  let left = segs.reduce((sum, [a, b]) => sum + Math.hypot(b[0] - a[0], b[1] - a[1]), 0) / 2;
  for (const [a, b] of segs) {
    const len = Math.hypot(b[0] - a[0], b[1] - a[1]);
    if (left <= len) {
      const t = len === 0 ? 0 : left / len;
      return [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t];
    }
    left -= len;
  }
  return points[points.length - 1] ?? [0, 0];
}

/** Every place a search can find. */
export const PLACES: Place[] = [
  ...DISTRICTS.flatMap((row, r) =>
    row.map(
      (name, c): Place => ({
        name,
        kind: "district",
        lat: CITY.minLat + (r + 0.5) * ROW,
        lon: CITY.minLon + (c + 0.5) * COL,
        note: "District",
      }),
    ),
  ),
  ...LANDMARKS,
  ...[...ROADS, RIVER].map((l): Place => {
    const [lat, lon] = middle(l.points);
    return { name: l.name, kind: "street", lat, lon, note: districtOf({ lat, lon }) };
  }),
];

const fold = (s: string) =>
  s
    .normalize("NFKD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9 ]+/g, " ")
    .replace(/\s+/g, " ")
    .trim();

/**
 * Places whose name matches the query, best first: names that start with it,
 * then names with a word that starts with it, then names that contain it.
 */
export function findPlaces(query: string, limit = 8): Place[] {
  const q = fold(query).slice(0, 60);
  if (!q) return [];
  const scored: { p: Place; score: number }[] = [];
  for (const p of PLACES) {
    const name = fold(p.name);
    let score = -1;
    if (name.startsWith(q)) score = 0;
    else if (name.split(" ").some((w) => w.startsWith(q))) score = 1;
    else if (name.includes(q)) score = 2;
    if (score >= 0) scored.push({ p, score });
  }
  scored.sort((a, b) => a.score - b.score || a.p.name.localeCompare(b.p.name));
  return scored.slice(0, limit).map((s) => s.p);
}

/** True for a point in the sea, south of the coast. */
export function inSea(p: Point): boolean {
  const segs = pairs(COAST);
  for (const [i, [[lat0, lon0], [lat1, lon1]]] of segs.entries()) {
    if (p.lon <= lon1 || i === segs.length - 1) {
      const t = lon1 === lon0 ? 0 : Math.min(1, Math.max(0, (p.lon - lon0) / (lon1 - lon0)));
      return p.lat < lat0 + (lat1 - lat0) * t;
    }
  }
  return false;
}
