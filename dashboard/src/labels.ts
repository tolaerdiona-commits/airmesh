import type { AqiBand, Category, ReadingSource, Severity } from "./types";

export const CATEGORY_LABEL: Record<Category, string> = {
  traffic: "Traffic",
  industrial: "Industrial",
  smoke: "Smoke",
  dust: "Dust",
  odor: "Odor",
  pollen: "Pollen",
  other: "Other",
};

export const SEVERITY_LABEL: Record<Severity, string> = {
  low: "Low",
  moderate: "Moderate",
  high: "High",
  severe: "Severe",
};

// Colors and names from the US EPA AQI.
export const AQI_BAND: Record<AqiBand, { label: string; color: string }> = {
  good: { label: "Good", color: "#00e400" },
  moderate: { label: "Moderate", color: "#ffff00" },
  unhealthy_sensitive: { label: "Unhealthy for sensitive groups", color: "#ff7e00" },
  unhealthy: { label: "Unhealthy", color: "#ff0000" },
  very_unhealthy: { label: "Very unhealthy", color: "#8f3f97" },
  hazardous: { label: "Hazardous", color: "#7e0023" },
};

export function timeAgo(iso: string, now: number): string {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (s < 60) return `${s}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  return `${Math.floor(s / 3600)} h ago`;
}

export const SOURCE_LABEL: Record<ReadingSource, string> = {
  simulated: "simulated",
  "sensor.community": "Sensor.Community",
  "open-meteo": "CAMS model via Open-Meteo",
};
