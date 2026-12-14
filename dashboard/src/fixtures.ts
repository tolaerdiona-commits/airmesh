import type { Alert, Sensor } from "./types";

export function sensor(over: Partial<Sensor> = {}): Sensor {
  return {
    sensor: "s-0001",
    ts: "2026-03-01T12:00:00Z",
    lat: 0.05,
    lon: 0.07,
    pm25: 12.3,
    pm10: 20,
    no2: 18,
    o3: 40,
    aqi: 57,
    category: "moderate",
    ...over,
  };
}

export function alert(over: Partial<Alert> = {}): Alert {
  return {
    id: "a-1",
    created: "2026-03-01T12:00:00Z",
    updated: "2026-03-01T12:05:00Z",
    lat: 0.05,
    lon: 0.07,
    category: "smoke",
    severity: "high",
    source: "report",
    status: "active",
    aqi: 160,
    title: "Smoke near Old Town",
    summary: "2 resident reports.",
    reports: 2,
    sensors: [],
    ...over,
  };
}
