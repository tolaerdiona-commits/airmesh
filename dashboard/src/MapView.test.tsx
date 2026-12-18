import { describe, expect, it } from "vitest";
import { tilesFor } from "./components/MapView";
import { H, W, toLat, toLon, toX, toY } from "./geo";

describe("map projection", () => {
  it("round-trips between map units and coordinates", () => {
    for (const [x, y] of [
      [0, 0],
      [480, 320],
      [W, H],
    ] as const) {
      expect(toX(toLon(x))).toBeCloseTo(x, 6);
      expect(toY(toLat(y))).toBeCloseTo(y, 6);
    }
  });
});

describe("tilesFor", () => {
  it("covers the whole area with a few base tiles that line up", () => {
    const tiles = tilesFor("https://tile.openstreetmap.org", 13, 0, W, 0, H);
    expect(tiles.length).toBeGreaterThanOrEqual(12);
    expect(tiles.length).toBeLessThanOrEqual(30);
    expect(tiles[0]?.src).toMatch(/^https:\/\/tile\.openstreetmap\.org\/13\/\d+\/\d+\.png$/);
    // The tiles reach past every edge of the map, so no gap shows.
    expect(Math.min(...tiles.map((t) => t.left))).toBeLessThanOrEqual(0);
    expect(Math.max(...tiles.map((t) => t.left + t.width))).toBeGreaterThanOrEqual(100);
    expect(Math.min(...tiles.map((t) => t.top))).toBeLessThanOrEqual(0);
    expect(Math.max(...tiles.map((t) => t.top + t.height))).toBeGreaterThanOrEqual(100);
    // Neighbouring tiles touch exactly.
    const row = tiles.filter((t) => t.top === tiles[0]?.top).sort((a, b) => a.left - b.left);
    for (let i = 1; i < row.length; i++) {
      const prev = row[i - 1];
      const cur = row[i];
      if (prev && cur) expect(cur.left).toBeCloseTo(prev.left + prev.width, 9);
    }
  });

  it("fetches only the visible part when zoomed in", () => {
    const all = tilesFor("https://t", 16, 0, W, 0, H);
    const part = tilesFor("https://t", 16, 400, 400 + W / 8, 300, 300 + H / 8);
    expect(part.length).toBeLessThan(all.length / 10);
  });
});
