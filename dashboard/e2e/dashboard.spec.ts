import { expect, test, type APIRequestContext, type Page } from "@playwright/test";

const GATEWAY = process.env.AIRMESH_GATEWAY_URL ?? "http://localhost:8080";

/** Collects console errors and CSP violations seen by the page. */
function watchPage(page: Page): string[] {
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
async function postWithRetry(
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

async function postReport(request: APIRequestContext, text: string, lat: number, lon: number) {
  const session = await postWithRetry(request, `${GATEWAY}/api/v1/session`, {});
  expect(session.status()).toBe(201);
  const { token } = (await session.json()) as { token: string };
  const res = await postWithRetry(request, `${GATEWAY}/api/v1/reports`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { text, lat, lon },
  });
  expect(res.status()).toBe(202);
}

test("loads, connects and draws live sensors with no errors", async ({ page }) => {
  const problems = watchPage(page);
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  await expect(page.locator("svg.map circle.sensor").first()).toBeVisible();
  const count = await page.locator("svg.map circle.sensor").count();
  expect(count).toBeGreaterThan(50);
  await expect(page.locator(".counts")).toContainText(`${count} sensors`);
  // Legend swatches get their colour from inline styles set by React; check
  // the CSP did not block them.
  const swatch = page.locator(".legend .swatch").first();
  const bg = await swatch.evaluate((el) => getComputedStyle(el).backgroundColor);
  expect(bg).not.toBe("rgba(0, 0, 0, 0)");
  expect(problems).toEqual([]);
});

test("a resident report appears in the feed and on the map", async ({ page, request, browserName }) => {
  const problems = watchPage(page);
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  // Different places per browser so the two runs do not merge into one alert.
  const lon = browserName === "chromium" ? 0.025 : 0.115;
  await postReport(request, `Pollen everywhere near the park, sneezing nonstop (${browserName})`, 0.085, lon);
  const card = page.locator("ol.feed li", { hasText: `sneezing nonstop (${browserName})` });
  await expect(card).toBeVisible();
  await card.locator("button").first().click();
  await expect(card).toHaveClass(/selected/);
  await expect(page.locator("svg.map .alert-marker.selected")).toHaveCount(1);
  expect(problems).toEqual([]);
});

test("report text containing HTML is shown as text", async ({ page, request, browserName }) => {
  const problems = watchPage(page);
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  const marker = `xss-${browserName}-${Date.now()}`;
  const text = `Smoke from a bin fire <img src=x onerror="alert('${marker}')"> ${marker}`;
  await postReport(request, text, 0.02, browserName === "chromium" ? 0.06 : 0.1);
  const card = page.locator("ol.feed li", { hasText: marker });
  await expect(card).toBeVisible();
  await expect(card.locator(".summary")).toContainText("<img src=x");
  await expect(page.locator("ol.feed img")).toHaveCount(0);
  expect(problems).toEqual([]);
});

test("filters hide and show alerts", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  await expect(page.locator("ol.feed li").first()).toBeVisible();
  const severity = page.getByRole("combobox");
  const options = await severity.locator("option").allTextContents();
  // The strictest level hides everything below it.
  await severity.selectOption({ index: options.length - 1 });
  const strict = await page.locator("ol.feed li.card").count();
  await severity.selectOption({ index: 0 });
  const all = await page.locator("ol.feed li.card").count();
  expect(all).toBeGreaterThanOrEqual(strict);
  // Untick every category: nothing is left.
  for (const box of await page.locator(".filters input[type=checkbox]").all()) {
    await box.uncheck();
  }
  await expect(page.getByText("No alerts match the filters.")).toBeVisible();
});

test("the CSP blocks requests to any other host", async ({ page }) => {
  await page.goto("/");
  const result = await page.evaluate(async () => {
    const violation = new Promise<string>((resolve) => {
      document.addEventListener("securitypolicyviolation", (e) => resolve(e.effectiveDirective), {
        once: true,
      });
      setTimeout(() => resolve("none"), 5000);
    });
    let fetched = false;
    try {
      // A loopback address on another port: allowed by nothing in the CSP.
      await fetch("http://127.0.0.1:9/");
      fetched = true;
    } catch {
      // expected
    }
    return { fetched, directive: await violation };
  });
  expect(result).toEqual({ fetched: false, directive: "connect-src" });
});
