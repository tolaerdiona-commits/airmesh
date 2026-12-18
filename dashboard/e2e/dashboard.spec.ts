import { expect, test } from "@playwright/test";
import { postReport, watchPage } from "./helpers";

test("loads, connects and draws live sensors with no errors", async ({ page }) => {
  const problems = watchPage(page);
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  await expect(page.locator("svg.map circle.sensor").first()).toBeVisible();
  const count = await page.locator("svg.map circle.sensor").count();
  expect(count).toBeGreaterThan(50);
  await expect(page.locator(".counts")).toContainText(`${count} sensors`);
  // The test stack runs simulated sensors, and the page says so.
  await expect(page.getByTestId("data-mode")).toHaveText("Simulated data");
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
  const lon = browserName === "chromium" ? 19.76 : 19.88;
  await postReport(request, `Pollen everywhere near the park, sneezing nonstop (${browserName})`, 41.365, lon);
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
  await postReport(request, text, 41.3, browserName === "chromium" ? 19.8067 : 19.86);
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
  const severity = page.getByLabel(/Minimum severity/);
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

test("the map shows a pollution layer, finds places and probes points", async ({ page }) => {
  const problems = watchPage(page);
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  await expect(page.locator("svg.map circle.sensor").first()).toBeVisible();

  // The pollution layer is drawn: some canvas pixels are coloured.
  await expect
    .poll(
      () =>
        page.locator("canvas.map-heat").evaluate((c: HTMLCanvasElement) => {
          const ctx = c.getContext("2d");
          if (!ctx) return 0;
          const { data } = ctx.getImageData(0, 0, c.width, c.height);
          let painted = 0;
          for (let i = 3; i < data.length; i += 4) if ((data[i] ?? 0) > 0) painted++;
          return painted;
        }),
      { timeout: 10000 },
    )
    .toBeGreaterThan(1000);

  // Search a place and see the air there.
  const search = page.getByRole("combobox", { name: "Search a place in Tirana" });
  await search.fill("skander");
  await page.getByRole("option", { name: /^Skanderbeg Square/ }).click();
  const card = page.getByRole("region", { name: "Air at Skanderbeg Square" });
  await expect(card).toBeVisible();
  await expect(card.getByTestId("place-aqi")).toHaveText(/^\d+$/);
  await expect(card).toContainText("simulated sensors");
  await expect(page.locator(".place-pin")).toHaveCount(1);

  // Click a point on the map.
  await page.getByRole("button", { name: "Show all of Tirana" }).click();
  const map = page.locator("svg.map");
  const box = await map.boundingBox();
  if (!box) throw new Error("map not laid out");
  // Pick a spot that is not on an alert marker (clicking one selects it).
  const spots = [0.3, 0.45, 0.6, 0.75].flatMap((fx) => [0.35, 0.55].map((fy) => [fx, fy] as const));
  const spot = await page.evaluate(
    ([b, candidates]) =>
      candidates.find(([fx, fy]) => {
        const el = document.elementFromPoint(b.x + b.width * fx, b.y + b.height * fy);
        return el !== null && !el.closest(".alert-marker, .map-controls");
      }),
    [box, spots] as const,
  );
  if (!spot) throw new Error("no free spot on the map");
  await page.mouse.click(box.x + box.width * spot[0], box.y + box.height * spot[1]);
  await expect(page.getByRole("region", { name: "Air at Point on the map" })).toBeVisible();
  expect(problems).toEqual([]);
});

test("place search asks the gateway only on Enter", async ({ page }) => {
  const problems = watchPage(page);
  const asked: string[] = [];
  page.on("request", (r) => {
    if (r.url().includes("/api/v1/places")) asked.push(r.url());
  });
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  const search = page.getByRole("combobox", { name: "Search a place in Tirana" });
  await search.fill("Pyramid");
  await expect(page.getByRole("option", { name: /^Pyramid of Tirana/ })).toBeVisible();
  expect(asked).toEqual([]);
  // The test stack has no outside geocoder, so the gateway answers from its list.
  await search.fill("Pyramid of");
  await page.getByRole("option", { name: /Search OpenStreetMap/ }).click();
  await expect(page.getByRole("option", { name: /^Pyramid of Tirana/ })).toBeVisible();
  await expect(page.getByText(/only the built-in list/)).toBeVisible();
  expect(asked).toHaveLength(1);
  expect(problems).toEqual([]);
});
