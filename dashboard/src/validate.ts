// Everything from the network is checked here before the UI sees it. The
// gateway validates too; this is the second line, in case it is wrong or
// replaced.

import {
  AQI_BANDS,
  CATEGORIES,
  CITY,
  READING_KINDS,
  READING_SOURCES,
  SEVERITIES,
  SOURCES,
  STATUSES,
  type Alert,
  type Sensor,
  type ServerMessage,
} from "./types";

export const MAX_MESSAGE_BYTES = 2 * 1024 * 1024;
const ID = /^[a-z0-9][a-z0-9-]{0,47}$/;

type Obj = Record<string, unknown>;

const isObj = (v: unknown): v is Obj => typeof v === "object" && v !== null && !Array.isArray(v);
const isNum = (v: unknown, min: number, max: number): v is number =>
  typeof v === "number" && Number.isFinite(v) && v >= min && v <= max;
const isStr = (v: unknown, min: number, max: number): v is string =>
  typeof v === "string" && v.length >= min && v.length <= max;
const isId = (v: unknown): v is string => typeof v === "string" && ID.test(v);
const isTime = (v: unknown): v is string =>
  isStr(v, 1, 40) && !Number.isNaN(Date.parse(v)) && /(Z|[+-]\d\d:\d\d)$/.test(v);
const oneOf = <T extends string>(list: readonly T[], v: unknown): v is T =>
  typeof v === "string" && (list as readonly string[]).includes(v);
const inCity = (lat: unknown, lon: unknown) =>
  isNum(lat, CITY.minLat, CITY.maxLat) && isNum(lon, CITY.minLon, CITY.maxLon);

export function parseSensor(v: unknown): Sensor | null {
  if (!isObj(v) || !isId(v.sensor) || !isTime(v.ts) || !inCity(v.lat, v.lon)) return null;
  if (!isNum(v.pm25, 0, 10000) || !isNum(v.pm10, 0, 10000)) return null;
  for (const k of ["no2", "o3"]) {
    if (v[k] !== undefined && !isNum(v[k], 0, 10000)) return null;
  }
  if (!isNum(v.aqi, 0, 500) || !Number.isInteger(v.aqi) || !oneOf(AQI_BANDS, v.category)) {
    return null;
  }
  // Older gateways send neither; their sensors were all simulated.
  const source = v.source === undefined ? "simulated" : v.source;
  const kind = v.kind === undefined ? "sensor" : v.kind;
  if (!oneOf(READING_SOURCES, source) || !oneOf(READING_KINDS, kind)) return null;
  const out: Sensor = {
    sensor: v.sensor,
    ts: v.ts,
    lat: v.lat as number,
    lon: v.lon as number,
    pm25: v.pm25,
    pm10: v.pm10,
    aqi: v.aqi,
    category: v.category,
    source,
    kind,
  };
  if (typeof v.no2 === "number") out.no2 = v.no2;
  if (typeof v.o3 === "number") out.o3 = v.o3;
  return out;
}

export function parseAlert(v: unknown): Alert | null {
  if (!isObj(v) || !isId(v.id) || !isTime(v.created) || !isTime(v.updated)) return null;
  if (!inCity(v.lat, v.lon)) return null;
  if (!oneOf(CATEGORIES, v.category) || !oneOf(SEVERITIES, v.severity)) return null;
  if (!oneOf(SOURCES, v.source) || !isNum(v.aqi, 0, 500) || !Number.isInteger(v.aqi)) return null;
  // Older gateways send no status; treat that as active.
  const status = v.status === undefined ? "active" : v.status;
  if (!oneOf(STATUSES, status)) return null;
  if (!isStr(v.title, 1, 120) || !isStr(v.summary, 0, 600)) return null;
  if (!isNum(v.reports, 0, 1e9) || !Number.isInteger(v.reports)) return null;
  if (!Array.isArray(v.sensors) || v.sensors.length > 20 || !v.sensors.every(isId)) return null;
  return {
    id: v.id,
    created: v.created,
    updated: v.updated,
    lat: v.lat as number,
    lon: v.lon as number,
    category: v.category,
    severity: v.severity,
    source: v.source,
    status,
    aqi: v.aqi,
    title: v.title,
    summary: v.summary,
    reports: v.reports,
    sensors: [...v.sensors],
  };
}

function parseList<T>(v: unknown, parse: (x: unknown) => T | null, max: number): T[] | null {
  if (!Array.isArray(v) || v.length > max) return null;
  const out: T[] = [];
  for (const item of v) {
    const p = parse(item);
    if (p !== null) out.push(p); // drop bad entries, keep the good ones
  }
  return out;
}

/** Parse one WebSocket message. Returns null for anything unexpected. */
export function parseMessage(raw: unknown): ServerMessage | null {
  if (typeof raw !== "string" || raw.length > MAX_MESSAGE_BYTES) return null;
  let v: unknown;
  try {
    v = JSON.parse(raw);
  } catch {
    return null;
  }
  if (!isObj(v)) return null;
  switch (v.type) {
    case "snapshot": {
      const sensors = parseList(v.sensors ?? [], parseSensor, 10000);
      const alerts = parseList(v.alerts ?? [], parseAlert, 1000);
      return sensors && alerts ? { type: "snapshot", sensors, alerts } : null;
    }
    case "sensors": {
      const sensors = parseList(v.sensors, parseSensor, 10000);
      return sensors ? { type: "sensors", sensors } : null;
    }
    case "alert": {
      const alert = parseAlert(v.alert);
      return alert ? { type: "alert", alert } : null;
    }
    default:
      return null;
  }
}
