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

export interface Sensor {
  sensor: string;
  ts: string;
  lat: number;
  lon: number;
  pm25: number;
  pm10: number;
  no2: number;
  o3: number;
  aqi: number;
  category: AqiBand;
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

// The synthetic city, matching the gateway's bounds.
export const CITY = { minLat: 0.01, maxLat: 0.09, minLon: 0.01, maxLon: 0.13 } as const;
