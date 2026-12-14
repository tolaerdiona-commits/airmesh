import { describe, expect, it } from "vitest";
import { RADIUS_M, aqiBand, aqiColor, estimateAt, fieldPixels } from "./field";
import { sensor } from "./fixtures";
import { distanceM } from "./geo";

describe("estimateAt", () => {
  it("returns a sensor's own reading at the sensor", () => {
    const s = sensor({ aqi: 80, pm25: 25 });
    const e = estimateAt({ lat: s.lat, lon: s.lon }, [s]);
    expect(e).toMatchObject({ aqi: 80, pm25: 25, used: 1 });
  });

  it("averages two sensors equally at their midpoint", () => {
    const a = sensor({ sensor: "a", lat: 0.05, lon: 0.07, aqi: 40, pm25: 10 });
    const b = sensor({ sensor: "b", lat: 0.05, lon: 0.074, aqi: 120, pm25: 40 });
    const e = estimateAt({ lat: 0.05, lon: 0.072 }, [a, b]);
    expect(e?.aqi).toBe(80);
    expect(e?.pm25).toBeCloseTo(25);
    expect(e?.used).toBe(2);
  });

  it("leans towards the nearer sensor", () => {
    const a = sensor({ sensor: "a", lat: 0.05, lon: 0.07, aqi: 40 });
    const b = sensor({ sensor: "b", lat: 0.05, lon: 0.074, aqi: 120 });
    const e = estimateAt({ lat: 0.05, lon: 0.071 }, [a, b]);
    expect(e?.aqi).toBeLessThan(60);
    expect(e?.nearest.sensor.sensor).toBe("a");
  });

  it("gives no estimate with no sensor in range", () => {
    const s = sensor({ lat: 0.05, lon: 0.07 });
    const far = { lat: 0.05, lon: 0.09 };
    expect(distanceM(s, far)).toBeGreaterThan(RADIUS_M);
    expect(estimateAt(far, [s])).toBeNull();
    expect(estimateAt(far, [])).toBeNull();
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
    const s = sensor({ lat: 0.05, lon: 0.07, aqi: 180 });
    const at = (c: number) => ({ lat: 0.05, lon: c === 0 ? 0.07 : 0.12 });
    const px = fieldPixels(2, 1, at, [s]);
    expect([px[0], px[1], px[2]]).toEqual(aqiColor(180));
    expect(px[3]).toBeGreaterThan(0);
    expect(px[7]).toBe(0);
  });

  it("skips cells it is told to", () => {
    const s = sensor({ lat: 0.05, lon: 0.07 });
    const px = fieldPixels(1, 1, () => s, [s], () => true);
    expect(px[3]).toBe(0);
  });
});
