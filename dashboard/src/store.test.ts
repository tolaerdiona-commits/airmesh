import { describe, expect, it } from "vitest";
import { alert, sensor } from "./fixtures";
import { MAX_ALERTS, applyMessage, emptyState, sortedAlerts } from "./store";

describe("applyMessage", () => {
  it("replaces everything on a snapshot", () => {
    let s = applyMessage(emptyState, { type: "alert", alert: alert({ id: "a-old" }) });
    s = applyMessage(s, { type: "snapshot", sensors: [sensor()], alerts: [alert()] });
    expect([...s.alerts.keys()]).toEqual(["a-1"]);
    expect(s.sensors.size).toBe(1);
  });

  it("keeps the newer version of an alert", () => {
    let s = applyMessage(emptyState, { type: "alert", alert: alert({ title: "new" }) });
    s = applyMessage(s, {
      type: "alert",
      alert: alert({ title: "old", updated: "2026-03-01T12:01:00Z" }),
    });
    expect(s.alerts.get("a-1")?.title).toBe("new");
  });

  it("ignores older sensor readings", () => {
    let s = applyMessage(emptyState, { type: "sensors", sensors: [sensor({ pm25: 10 })] });
    s = applyMessage(s, {
      type: "sensors",
      sensors: [sensor({ pm25: 99, ts: "2026-03-01T11:00:00Z" })],
    });
    expect(s.sensors.get("s-0001")?.pm25).toBe(10);
  });

  it("does not change the previous state", () => {
    const before = applyMessage(emptyState, { type: "alert", alert: alert() });
    applyMessage(before, { type: "alert", alert: alert({ id: "a-2" }) });
    expect(before.alerts.size).toBe(1);
  });

  it("caps alerts, dropping the least recently updated", () => {
    let s = emptyState;
    for (let i = 0; i <= MAX_ALERTS; i++) {
      const t = new Date(Date.UTC(2026, 2, 1, 12, 0, i)).toISOString();
      s = applyMessage(s, { type: "alert", alert: alert({ id: `a-${i}`, updated: t }) });
    }
    expect(s.alerts.size).toBe(MAX_ALERTS);
    expect(s.alerts.has("a-0")).toBe(false);
    expect(sortedAlerts(s.alerts)[0]?.id).toBe(`a-${MAX_ALERTS}`);
  });
});
