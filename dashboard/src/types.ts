export const CATEGORIES = [
  "traffic",
  "industrial",
  "smoke",
  "dust",
  "odor",
  "pollen",
  "other",
] as const;
export type Category = (typeof CATEGORIES)[number];

export const SEVERITIES = ["low", "moderate", "high", "severe"] as const;
export type Severity = (typeof SEVERITIES)[number];

export const SOURCES = ["sensor", "report", "mixed"] as const;
export type Source = (typeof SOURCES)[number];

export const STATUSES = ["active", "cleared"] as const;
export type AlertStatus = (typeof STATUSES)[number];

// US EPA AQI bands, as the gateway names them.
export const AQI_BANDS = [
  "good",
  "moderate",
  "unhealthy_sensitive",
  "unhealthy",
  "very_unhealthy",
  "hazardous",
] as const;
export type AqiBand = (typeof AQI_BANDS)[number];

// Where a reading comes from. "simulated" sensors are made up; the other
// two are real public data for Tirana.
export const READING_SOURCES = ["simulated", "sensor.community", "open-meteo"] as const;
export type ReadingSource = (typeof READING_SOURCES)[number];

// A "sensor" reading is a measurement at a point; a "model" reading is the
// CAMS model's estimate for the area around a point (about 11 km cells).
export const READING_KINDS = ["sensor", "model"] as const;
export type ReadingKind = (typeof READING_KINDS)[number];

export interface Sensor {
  sensor: string;
  ts: string;
  lat: number;
  lon: number;
  pm25: number;
  pm10: number;
  /** Not measured by low-cost particle sensors. */
  no2?: number;
  o3?: number;
  aqi: number;
  category: AqiBand;
  source: ReadingSource;
  kind: ReadingKind;
}

export interface Alert {
  id: string;
  created: string;
  updated: string;
  lat: number;
  lon: number;
  category: Category;
  severity: Severity;
  source: Source;
  /** "cleared" once the sensors behind a sensor-only alert are back to normal. */
  status: AlertStatus;
  aqi: number;
  title: string;
  summary: string;
  reports: number;
  sensors: string[];
}

export type ServerMessage =
  | { type: "snapshot"; sensors: Sensor[]; alerts: Alert[] }
  | { type: "sensors"; sensors: Sensor[] }
  | { type: "alert"; alert: Alert };

// The service area over Tirana, matching the gateway's bounds
// (internal/tirana in Go).
export const CITY = { minLat: 41.29, maxLat: 41.37, minLon: 19.74, maxLon: 19.9 } as const;
