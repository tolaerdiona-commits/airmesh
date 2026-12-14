import { describe, expect, it } from "vitest";
import { alert, sensor } from "./fixtures";
import { MAX_MESSAGE_BYTES, parseAlert, parseMessage, parseSensor } from "./validate";

describe("parseMessage", () => {
  it("accepts the three message types", () => {
    const snap = parseMessage(JSON.stringify({ type: "snapshot", sensors: [sensor()], alerts: [alert()] }));
    expect(snap).toEqual({ type: "snapshot", sensors: [sensor()], alerts: [alert()] });
    expect(parseMessage(JSON.stringify({ type: "sensors", sensors: [sensor()] }))?.type).toBe("sensors");
    expect(parseMessage(JSON.stringify({ type: "alert", alert: alert() }))?.type).toBe("alert");
  });

  it.each([
    ["not JSON", "{"],
    ["not an object", "[1,2]"],
    ["unknown type", JSON.stringify({ type: "exec", cmd: "x" })],
    ["bad alert", JSON.stringify({ type: "alert", alert: { id: "a-1" } })],
    ["sensors not a list", JSON.stringify({ type: "sensors", sensors: "x" })],
  ])("rejects %s", (_, raw) => {
    expect(parseMessage(raw)).toBeNull();
  });

  it("rejects non-string and oversized data", () => {
    expect(parseMessage(new ArrayBuffer(4))).toBeNull();
    expect(parseMessage(" ".repeat(MAX_MESSAGE_BYTES + 1))).toBeNull();
  });

  it("drops bad entries but keeps good ones", () => {
    const m = parseMessage(
      JSON.stringify({ type: "sensors", sensors: [sensor(), sensor({ pm25: -1 })] }),
    );
    expect(m).toEqual({ type: "sensors", sensors: [sensor()] });
  });
});

describe("parseAlert", () => {
  it.each([
    { id: "../etc" },
    { category: "fire" },
    { severity: "extreme" },
    { source: "admin" },
    { status: "resolved" },
    { aqi: 501 },
    { aqi: 1.5 },
    { lat: 1 },
    { title: "" },
    { title: "x".repeat(121) },
    { summary: "x".repeat(601) },
    { reports: -1 },
    { sensors: Array(21).fill("s-1") },
    { sensors: ["<b>"] },
    { updated: "yesterday" },
    { updated: "2026-03-01T12:00:00" },
  ])("rejects %o", (change) => {
    expect(parseAlert({ ...alert(), ...change })).toBeNull();
  });

  it("reads a missing status as active", () => {
    const noStatus: Record<string, unknown> = { ...alert() };
    delete noStatus.status;
    expect(parseAlert(noStatus)?.status).toBe("active");
    expect(parseAlert({ ...alert(), status: "cleared" })?.status).toBe("cleared");
  });

  it("drops unknown fields", () => {
    expect(parseAlert({ ...alert(), html: "<script>" })).toEqual(alert());
  });
});

describe("parseSensor", () => {
  it.each([{ sensor: "S 1" }, { pm25: Number.NaN }, { no2: 1e6 }, { category: "fine" }, { lon: 0.5 }])(
    "rejects %o",
    (change) => {
      expect(parseSensor({ ...sensor(), ...change })).toBeNull();
    },
  );
});
