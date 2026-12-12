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
