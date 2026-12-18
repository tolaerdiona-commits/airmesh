/** The gateway URL, from VITE_GATEWAY_URL at build time. */
export function gatewayUrl(): string {
  const v = import.meta.env.VITE_GATEWAY_URL;
  const raw = typeof v === "string" && v !== "" ? v : "http://localhost:8080";
  const u = new URL(raw);
  if (u.protocol !== "http:" && u.protocol !== "https:") {
    throw new Error("VITE_GATEWAY_URL must be an http or https URL");
  }
  return u.origin;
}

/** The map tile server, from VITE_TILE_URL at build time, or null for no
 * tiles. Tiles are fetched as {base}/{z}/{x}/{y}.png. */
export function tileUrl(): string | null {
  const v = import.meta.env.VITE_TILE_URL;
  const raw = typeof v === "string" ? v : "https://tile.openstreetmap.org";
  if (raw === "") return null;
  const u = new URL(raw);
  if (u.protocol !== "https:") throw new Error("VITE_TILE_URL must be an https URL");
  return u.origin;
}
