import { describe, expect, it } from "vitest";
import { MODEL_RADIUS_M, RADIUS_M, aqiBand, aqiColor, estimateAt, fieldPixels } from "./field";
import { sensor } from "./fixtures";
import { distanceM } from "./geo";

// In Tirana, 0.004° of longitude is about 330 m.
describe("estimateAt", () => {
  it("returns a sensor's own reading at the sensor", () => {
    const s = sensor({ aqi: 80, pm25: 25 });
    const e = estimateAt({ lat: s.lat, lon: s.lon }, [s]);
    expect(e).toMatchObject({ aqi: 80, pm25: 25, used: 1, basis: "sensors" });
  });

  it("averages two sensors equally at their midpoint", () => {
    const a = sensor({ sensor: "a", lat: 41.33, lon: 19.82, aqi: 40, pm25: 10 });
    const b = sensor({ sensor: "b", lat: 41.33, lon: 19.824, aqi: 120, pm25: 40 });
    const e = estimateAt({ lat: 41.33, lon: 19.822 }, [a, b]);
    expect(e?.aqi).toBe(80);
    expect(e?.pm25).toBeCloseTo(25);
    expect(e?.used).toBe(2);
  });

  it("leans towards the nearer sensor", () => {
    const a = sensor({ sensor: "a", lat: 41.33, lon: 19.82, aqi: 40 });
    const b = sensor({ sensor: "b", lat: 41.33, lon: 19.824, aqi: 120 });
    const e = estimateAt({ lat: 41.33, lon: 19.821 }, [a, b]);
    expect(e?.aqi).toBeLessThan(60);
    expect(e?.nearest?.sensor.sensor).toBe("a");
  });

  it("gives no estimate with nothing in range", () => {
    const s = sensor({ lat: 41.33, lon: 19.8 });
    const far = { lat: 41.33, lon: 19.85 };
    expect(distanceM(s, far)).toBeGreaterThan(RADIUS_M);
    expect(estimateAt(far, [s])).toBeNull();
    expect(estimateAt(far, [])).toBeNull();
  });

  it("falls back to the model where no sensor is near, and says so", () => {
    const s = sensor({ sensor: "sc-1", lat: 41.33, lon: 19.76, aqi: 150, source: "sensor.community" });
    const m = sensor({ sensor: "om-r1c2", lat: 41.33, lon: 19.84, aqi: 60, source: "open-meteo", kind: "model" });
    const here = { lat: 41.33, lon: 19.85 };
    expect(distanceM(m, here)).toBeLessThan(MODEL_RADIUS_M);
    const e = estimateAt(here, [s, m]);
    expect(e).toMatchObject({ aqi: 60, basis: "model", used: 1 });
    expect(e?.nearest?.sensor.sensor).toBe("sc-1");
    // A measurement nearby wins over the model.
    expect(estimateAt({ lat: 41.33, lon: 19.761 }, [s, m])?.basis).toBe("sensors");
  });

  it("never counts a model value as a measurement", () => {
    const m = sensor({ sensor: "om-r0c0", kind: "model", source: "open-meteo", aqi: 90 });
    const e = estimateAt({ lat: m.lat, lon: m.lon }, [m]);
    expect(e?.basis).toBe("model");
    expect(e?.nearest).toBeNull();
  });
});

describe("colours", () => {
  it("uses the EPA colours at band edges and blends between them", () => {
    expect(aqiColor(0)).toEqual([0, 228, 0]);
    expect(aqiColor(100)).toEqual([255, 255, 0]);
    expect(aqiColor(200)).toEqual([255, 0, 0]);
    expect(aqiColor(999)).toEqual([126, 0, 35]);
    const mid = aqiColor(62.5);
    expect(mid[0]).toBeGreaterThan(0);
    expect(mid[0]).toBeLessThan(255);
  });

  it("names the band", () => {
    expect(aqiBand(50)).toBe("good");
    expect(aqiBand(51)).toBe("moderate");
    expect(aqiBand(150)).toBe("unhealthy_sensitive");
    expect(aqiBand(151)).toBe("unhealthy");
    expect(aqiBand(301)).toBe("hazardous");
  });
});

describe("fieldPixels", () => {
  it("colours cells near a sensor and leaves the rest clear", () => {
    const s = sensor({ lat: 41.33, lon: 19.8, aqi: 180 });
    const at = (c: number) => ({ lat: 41.33, lon: c === 0 ? 19.8 : 19.88 });
    const px = fieldPixels(2, 1, at, [s]);
    expect([px[0], px[1], px[2]]).toEqual(aqiColor(180));
    expect(px[3]).toBeGreaterThan(0);
    expect(px[7]).toBe(0);
  });

  it("draws model-filled cells fainter than measured ones", () => {
    const s = sensor({ lat: 41.33, lon: 19.8, aqi: 100 });
    const m = sensor({ sensor: "om-r0c0", lat: 41.33, lon: 19.86, aqi: 100, kind: "model", source: "open-meteo" });
    const at = (c: number) => ({ lat: 41.33, lon: c === 0 ? 19.8 : 19.87 });
    const px = fieldPixels(2, 1, at, [s, m]);
    expect(px[7]).toBeGreaterThan(0);
    expect(px[7]).toBeLessThan(px[3] ?? 0);
  });
});
