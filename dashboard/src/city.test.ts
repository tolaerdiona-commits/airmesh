import { describe, expect, it } from "vitest";
import { DISTRICTS, LANDMARKS, PLACES, districtOf, findPlaces, inSea } from "./city";
import { insideCity } from "./geo";

describe("findPlaces", () => {
  it("finds a landmark by the start of its name", () => {
    expect(findPlaces("old m")[0]?.name).toBe("Old Mill");
  });

  it("ranks name starts before word starts before other matches", () => {
    const names = findPlaces("park").map((p) => p.name);
    expect(names[0]).toBe("Park Row");
    expect(names).toContain("Ridge Park");
  });

  it("ignores case, accents and punctuation", () => {
    expect(findPlaces("CHÚRCH-square")[0]?.name).toBe("Church Square");
  });

  it("returns nothing for an empty query or an unknown place", () => {
    expect(findPlaces("   ")).toEqual([]);
    expect(findPlaces("Tirana")).toEqual([]);
  });

  it("limits the number of results", () => {
    expect(findPlaces("r", 3)).toHaveLength(3);
  });
});

describe("the city", () => {
  it("puts every place inside the city and on land", () => {
    for (const p of PLACES) {
      expect(insideCity(p), p.name).toBe(true);
      expect(inSea(p), p.name).toBe(false);
    }
  });

  it("names districts on the same 3 by 3 grid as the AI service", () => {
    expect(districtOf({ lat: 0.011, lon: 0.011 })).toBe("West Docks");
    expect(districtOf({ lat: 0.05, lon: 0.07 })).toBe("Old Town");
    expect(districtOf({ lat: 0.089, lon: 0.129 })).toBe("Ridge Park");
    expect(DISTRICTS.flat()).toHaveLength(9);
  });

  it("gives each landmark its district", () => {
    for (const l of LANDMARKS) expect(l.note).toBe(districtOf(l));
  });

  it("knows the sea from the land", () => {
    expect(inSea({ lat: 0.0105, lon: 0.07 })).toBe(true);
    expect(inSea({ lat: 0.02, lon: 0.07 })).toBe(false);
  });
});
