import { CITY } from "./types";

/** Map drawing size in SVG units. The service area keeps this 3:2 shape. */
export const W = 960;
export const H = 640;

const rad = (d: number) => (d * Math.PI) / 180;
const deg = (r: number) => (r * 180) / Math.PI;

/** Web Mercator y for a latitude, as map tiles use. */
const mercY = (lat: number) => Math.log(Math.tan(Math.PI / 4 + rad(lat) / 2));
const latOfMercY = (y: number) => deg(2 * Math.atan(Math.exp(y)) - Math.PI / 2);
const Y_TOP = mercY(CITY.maxLat);
const Y_BOTTOM = mercY(CITY.minLat);

// x is linear in longitude and y linear in Mercator y, so map tiles line up.
export const toX = (lon: number) => ((lon - CITY.minLon) / (CITY.maxLon - CITY.minLon)) * W;
export const toY = (lat: number) => ((Y_TOP - mercY(lat)) / (Y_TOP - Y_BOTTOM)) * H;
export const toLon = (x: number) => CITY.minLon + (x / W) * (CITY.maxLon - CITY.minLon);
export const toLat = (y: number) => latOfMercY(Y_TOP - (y / H) * (Y_TOP - Y_BOTTOM));

export interface Point {
  lat: number;
  lon: number;
}

const EARTH_RADIUS_M = 6_371_000;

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

/** Tile x of a longitude at zoom z, as a fraction (Web Mercator). */
export const tileX = (lon: number, z: number) => ((lon + 180) / 360) * 2 ** z;
/** Tile y of a latitude at zoom z, as a fraction (Web Mercator). */
export const tileY = (lat: number, z: number) => ((1 - mercY(lat) / Math.PI) / 2) * 2 ** z;
/** Longitude of a tile's west edge. */
export const lonOfTile = (x: number, z: number) => (x / 2 ** z) * 360 - 180;
/** Latitude of a tile's north edge. */
export const latOfTile = (y: number, z: number) => latOfMercY(Math.PI * (1 - (2 * y) / 2 ** z));
