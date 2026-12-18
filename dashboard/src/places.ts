// Places in Tirana for search and for naming a point on the map.
//
// PLACES is a short built-in list, kept in step with internal/tirana in Go
// and the AI service (services/ai/src/airmesh_ai/geo.py). Coordinates come
// from each place's Wikipedia article (docs/DECISIONS.md D21). Anything else
// is found through OpenStreetMap by the gateway, only when the user presses
// Enter, as the OpenStreetMap search policy asks.
import { gatewayUrl } from "./config";
import { distanceM, insideCity, type Point } from "./geo";

export interface Place extends Point {
  name: string;
  /** What it is, e.g. "square", "park", "road". */
  kind: string;
  source: "list" | "openstreetmap";
}

export const PLACES: readonly Place[] = [
  { name: "Skanderbeg Square", kind: "square", lat: 41.32833, lon: 19.81833, source: "list" },
  { name: "New Bazaar (Pazari i Ri)", kind: "landmark", lat: 41.33009, lon: 19.8247, source: "list" },
  { name: "Fortress of Justinian", kind: "landmark", lat: 41.32639, lon: 19.82194, source: "list" },
  { name: "Pyramid of Tirana", kind: "landmark", lat: 41.32306, lon: 19.82139, source: "list" },
  { name: "Mother Teresa Square", kind: "square", lat: 41.3179, lon: 19.8213, source: "list" },
  { name: "Grand Park of Tirana", kind: "park", lat: 41.31278, lon: 19.82222, source: "list" },
  { name: "Botanical Gardens", kind: "park", lat: 41.31028, lon: 19.80611, source: "list" },
  { name: "Tirana Zoo", kind: "park", lat: 41.30781, lon: 19.80939, source: "list" },
  { name: "Farka Lake", kind: "lake", lat: 41.31472, lon: 19.86056, source: "list" },
  { name: "Laprakë", kind: "neighbourhood", lat: 41.33944, lon: 19.79444, source: "list" },
  { name: "Ali Demi", kind: "neighbourhood", lat: 41.3275, lon: 19.82944, source: "list" },
  { name: "Allias", kind: "neighbourhood", lat: 41.34694, lon: 19.83639, source: "list" },
];

/** Lower case, no accents, punctuation as spaces. */
export function fold(s: string): string {
  return s
    .normalize("NFD")
    .replace(/\p{Mn}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, " ")
    .trim();
}

/** Built-in places matching a query: name starts with it, then a word
 * starts with it, then the name contains it. */
export function findPlaces(query: string, limit = 8): Place[] {
  const q = fold(query.slice(0, 60));
  if (q === "") return [];
  const scored: [number, Place][] = [];
  for (const p of PLACES) {
    const n = fold(p.name);
    const score = n.startsWith(q) ? 0 : ` ${n}`.includes(` ${q}`) ? 1 : n.includes(q) ? 2 : -1;
    if (score >= 0) scored.push([score, p]);
  }
  scored.sort((a, b) => a[0] - b[0] || a[1].name.localeCompare(b[1].name));
  return scored.slice(0, limit).map(([, p]) => p);
}

const NEAR_M = 2500;

/** A short line for a point: the nearest listed place within 2.5 km. */
export function describePoint(p: Point): string {
  let best = NEAR_M;
  let name: string | null = null;
  for (const pl of PLACES) {
    const d = distanceM(p, pl);
    if (d <= best) {
      best = d;
      name = pl.name;
    }
  }
  return name ? `Near ${name}` : "Tirana";
}

export interface OnlineResult {
  places: Place[];
  /** True when OpenStreetMap was searched. */
  online: boolean;
  note?: string;
}

/** Searches the gateway, which adds OpenStreetMap results when it can. */
export async function searchOnline(query: string, signal?: AbortSignal): Promise<OnlineResult> {
  const q = query.trim().slice(0, 60);
  const res = await fetch(`${gatewayUrl()}/api/v1/places?q=${encodeURIComponent(q)}`, signal ? { signal } : {});
  if (!res.ok) throw new Error(`place search failed (${res.status})`);
  return parseOnline(await res.json());
}

const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v);

/** Checks a place search reply; drops entries that are not valid places. */
export function parseOnline(v: unknown): OnlineResult {
  if (!isObj(v) || !Array.isArray(v.places)) return { places: [], online: false };
  const places: Place[] = [];
  for (const p of v.places.slice(0, 8)) {
    if (!isObj(p)) continue;
    const { name, kind, lat, lon, source } = p;
    if (typeof name !== "string" || name.length < 1 || name.length > 120) continue;
    if (typeof kind !== "string" || kind.length > 40) continue;
    if (typeof lat !== "number" || typeof lon !== "number" || !insideCity({ lat, lon })) continue;
    if (source !== "list" && source !== "openstreetmap") continue;
    places.push({ name, kind: kind || "place", lat, lon, source });
  }
  const note = typeof v.note === "string" && v.note.length <= 200 ? v.note : undefined;
  return { places, online: v.online === true, ...(note ? { note } : {}) };
}
