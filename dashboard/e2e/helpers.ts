// Shared helpers for the browser tests and the demo recording.
import { expect, type APIRequestContext, type Page } from "@playwright/test";

export const GATEWAY = process.env.AIRMESH_GATEWAY_URL ?? "http://localhost:8080";

/** Collects console errors and CSP violations seen by the page. */
export function watchPage(page: Page): string[] {
  const problems: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error") problems.push(`console: ${m.text()}`);
  });
  page.on("pageerror", (e) => problems.push(`page error: ${e.message}`));
  page.on("dialog", (d) => {
    problems.push(`dialog: ${d.message()}`);
    void d.dismiss();
  });
  return problems;
}

/** POSTs with retries that honour the gateway's 429 Retry-After. */
export async function postWithRetry(
  request: APIRequestContext,
  url: string,
  options: Parameters<APIRequestContext["post"]>[1],
) {
  for (let attempt = 0; ; attempt++) {
    const res = await request.post(url, options);
    if (res.status() !== 429 || attempt >= 4) return res;
    const wait = Number(res.headers()["retry-after"] ?? "10");
    await new Promise((r) => setTimeout(r, Math.min(Math.max(wait, 1), 70) * 1000));
  }
}

export async function postReport(request: APIRequestContext, text: string, lat: number, lon: number) {
  const session = await postWithRetry(request, `${GATEWAY}/api/v1/session`, {});
  expect(session.status()).toBe(201);
  const { token } = (await session.json()) as { token: string };
  const res = await postWithRetry(request, `${GATEWAY}/api/v1/reports`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { text, lat, lon },
  });
  expect(res.status()).toBe(202);
}
