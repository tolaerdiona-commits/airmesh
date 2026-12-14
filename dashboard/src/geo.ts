import { CITY } from "./types";

/** Map drawing size in SVG units. The map keeps this 3:2 shape at any size. */
export const W = 960;
export const H = 640;

export const toX = (lon: number) => ((lon - CITY.minLon) / (CITY.maxLon - CITY.minLon)) * W;
export const toY = (lat: number) => H - ((lat - CITY.minLat) / (CITY.maxLat - CITY.minLat)) * H;
export const toLon = (x: number) => CITY.minLon + (x / W) * (CITY.maxLon - CITY.minLon);
export const toLat = (y: number) => CITY.minLat + ((H - y) / H) * (CITY.maxLat - CITY.minLat);

export interface Point {
  lat: number;
  lon: number;
}

const EARTH_RADIUS_M = 6_371_000;
const rad = (d: number) => (d * Math.PI) / 180;

/** Great-circle distance in metres. */
export function distanceM(a: Point, b: Point): number {
  const dp = rad(b.lat - a.lat);
  const dl = rad(b.lon - a.lon);
  const h =
    Math.sin(dp / 2) ** 2 + Math.cos(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.sin(dl / 2) ** 2;
  return 2 * EARTH_RADIUS_M * Math.asin(Math.sqrt(Math.min(1, h)));
}

export function insideCity(p: Point): boolean {
  return (
    p.lat >= CITY.minLat && p.lat <= CITY.maxLat && p.lon >= CITY.minLon && p.lon <= CITY.maxLon
  );
}

export function formatDistance(m: number): string {
  return m < 1000 ? `${Math.round(m / 10) * 10} m` : `${(m / 1000).toFixed(1)} km`;
}
