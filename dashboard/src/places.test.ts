import { describe, expect, it } from "vitest";
import { insideCity } from "./geo";
import { PLACES, describePoint, findPlaces, fold, parseOnline } from "./places";

describe("findPlaces", () => {
  it("finds by the start of the name, ignoring case and accents", () => {
    expect(findPlaces("skander")[0]?.name).toBe("Skanderbeg Square");
    expect(findPlaces("LAPRAKE")[0]?.name).toBe("Laprakë");
  });

  it("puts whole-name matches before word and inner matches", () => {
    const names = findPlaces("park").map((p) => p.name);
    expect(names).toEqual(["Grand Park of Tirana"]);
    expect(findPlaces("square").map((p) => p.name)).toEqual(["Mother Teresa Square", "Skanderbeg Square"]);
  });

  it("returns nothing for an empty query and respects the limit", () => {
    expect(findPlaces("   ")).toEqual([]);
    expect(findPlaces("a", 3)).toHaveLength(3);
  });
});

describe("places", () => {
  it("are all inside the service area and unique", () => {
    for (const p of PLACES) expect(insideCity(p), p.name).toBe(true);
    expect(new Set(PLACES.map((p) => p.name)).size).toBe(PLACES.length);
  });

  it("name a point after the nearest place within 2.5 km", () => {
    expect(describePoint({ lat: 41.3284, lon: 19.8185 })).toBe("Near Skanderbeg Square");
    expect(describePoint({ lat: 41.295, lon: 19.745 })).toBe("Tirana");
  });

  it("folds names for matching", () => {
    expect(fold("Rruga e Kavajës, 12")).toBe("rruga e kavajes 12");
  });
});

describe("parseOnline", () => {
  it("keeps valid places and drops the rest", () => {
    const r = parseOnline({
      online: true,
      places: [
        { name: "Rruga e Kavajës", kind: "road", lat: 41.325, lon: 19.8, source: "openstreetmap" },
        { name: "Durrës", kind: "city", lat: 41.32, lon: 19.45, source: "openstreetmap" },
        { name: "x", kind: "road", lat: "41.3", lon: 19.8, source: "openstreetmap" },
        { name: "y", kind: "road", lat: 41.33, lon: 19.8, source: "somewhere" },
      ],
    });
    expect(r.online).toBe(true);
    expect(r.places.map((p) => p.name)).toEqual(["Rruga e Kavajës"]);
    expect(parseOnline("nope")).toEqual({ places: [], online: false });
  });
});
