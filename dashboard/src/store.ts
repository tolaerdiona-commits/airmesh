import type { Alert, Sensor, ServerMessage } from "./types";

export const MAX_SENSORS = 5000;
export const MAX_ALERTS = 200;

export interface LiveState {
  sensors: ReadonlyMap<string, Sensor>;
  alerts: ReadonlyMap<string, Alert>;
}

export const emptyState: LiveState = { sensors: new Map(), alerts: new Map() };

function putAlert(alerts: Map<string, Alert>, a: Alert): void {
  const old = alerts.get(a.id);
  if (old && Date.parse(old.updated) >= Date.parse(a.updated)) return;
  alerts.set(a.id, a);
  if (alerts.size > MAX_ALERTS) {
    let oldest: Alert | undefined;
    for (const x of alerts.values()) {
      if (!oldest || Date.parse(x.updated) < Date.parse(oldest.updated)) oldest = x;
    }
    if (oldest) alerts.delete(oldest.id);
  }
}

function putSensor(sensors: Map<string, Sensor>, s: Sensor): void {
  const old = sensors.get(s.sensor);
  if (old && Date.parse(old.ts) >= Date.parse(s.ts)) return;
  if (!old && sensors.size >= MAX_SENSORS) return;
  sensors.set(s.sensor, s);
}

/** Apply a server message. Returns a new state object; inputs are not changed. */
export function applyMessage(state: LiveState, msg: ServerMessage): LiveState {
  switch (msg.type) {
    case "snapshot": {
      const sensors = new Map<string, Sensor>();
      const alerts = new Map<string, Alert>();
      msg.sensors.forEach((s) => putSensor(sensors, s));
      msg.alerts.forEach((a) => putAlert(alerts, a));
      return { sensors, alerts };
    }
    case "sensors": {
      const sensors = new Map(state.sensors);
      msg.sensors.forEach((s) => putSensor(sensors, s));
      return { ...state, sensors };
    }
    case "alert": {
      const alerts = new Map(state.alerts);
      putAlert(alerts, msg.alert);
      return { ...state, alerts };
    }
  }
}

export const SEVERITY_RANK = { low: 0, moderate: 1, high: 2, severe: 3 } as const;

export function sortedAlerts(alerts: ReadonlyMap<string, Alert>): Alert[] {
  return [...alerts.values()].sort((a, b) => Date.parse(b.updated) - Date.parse(a.updated));
}
