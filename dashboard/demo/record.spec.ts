// A narrated walkthrough of the dashboard, recorded as a video. It posts
// synthetic resident reports (fake text, fake places) and waits for real
// sensor spikes from the load generator. Every sensor and place is in a
// made-up city. Screenshots go next to the video.
import { expect, test, type Page } from "@playwright/test";
import { postReport, watchPage } from "../e2e/helpers";

const OUT = process.env.AIRMESH_DEMO_OUT ?? "/tmp/airmesh-demo";

/** Shows a caption over the page. Set through the DOM, so the CSP allows it. */
async function caption(page: Page, text: string, holdMs = 3500) {
  await page.evaluate((t) => {
    let el = document.getElementById("demo-caption");
    if (!el) {
      el = document.createElement("div");
      el.id = "demo-caption";
      Object.assign(el.style, {
        position: "fixed",
        left: "50%",
        bottom: "24px",
        transform: "translateX(-50%)",
        maxWidth: "80%",
        padding: "12px 20px",
        borderRadius: "10px",
        background: "rgba(15, 23, 42, 0.88)",
        color: "#fff",
        font: "600 20px/1.35 system-ui, sans-serif",
        textAlign: "center",
        zIndex: "9999",
        pointerEvents: "none",
      });
      document.body.appendChild(el);
    }
    el.textContent = t;
  }, text);
  await page.waitForTimeout(holdMs);
}

async function shot(page: Page, name: string) {
  await page.screenshot({ path: `${OUT}/${name}.png` });
}

test("AirMesh walkthrough", async ({ page, request }) => {
  const problems = watchPage(page);
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  await expect(page.locator("svg.map circle.sensor").first()).toBeVisible();
  await caption(page, "AirMesh: 150 simulated air quality sensors streaming live over TLS 1.3");
  await caption(page, "Each dot is a sensor, coloured by its PM2.5 air quality index");
  await caption(page, "The shaded layer estimates the air between sensors, from those within 1.5 km");
  await shot(page, "01-live-map");

  await caption(page, "A resident reports smoke near the old mill", 1500);
  await postReport(request, "Thick black smoke from a fire behind the old mill", 0.05, 0.04);
  const smoke = page.locator("ol.feed li", { hasText: /smoke/i }).first();
  await expect(smoke).toBeVisible();
  await caption(page, "The AI service classifies the text offline and raises an alert");

  await caption(page, "A second resident reports the same fire in different words", 1500);
  await postReport(request, "Smoke near the mill, smells like burning plastic", 0.051, 0.041);
  await expect(smoke).toContainText("2 resident reports");
  await smoke.locator("button").first().click();
  await caption(page, "Both reports are merged into one alert, shown on the map");
  await shot(page, "02-merged-report");

  await caption(page, "Search any place in the city to see the air there", 1500);
  await page.getByRole("combobox", { name: "Search a place" }).pressSequentially("old mill", { delay: 90 });
  await page.waitForTimeout(600);
  await page.getByRole("option", { name: /Old Mill/ }).click();
  await expect(page.getByRole("region", { name: "Air at Old Mill" })).toBeVisible();
  await caption(page, "The map zooms in, and the card shows the estimated AQI, the nearest sensor and nearby alerts", 5000);
  await shot(page, "03-place-search");

  await caption(page, "Drag to move around, and click anywhere to check that spot", 1500);
  const map = page.locator(".map-frame");
  const box = await map.boundingBox();
  if (!box) throw new Error("map not laid out");
  await page.mouse.move(box.x + box.width * 0.5, box.y + box.height * 0.5);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width * 0.3, box.y + box.height * 0.6, { steps: 15 });
  await page.mouse.up();
  await page.waitForTimeout(500);
  await page.mouse.click(box.x + box.width * 0.62, box.y + box.height * 0.38);
  await expect(page.getByRole("region", { name: "Air at Point on the map" })).toBeVisible();
  await caption(page, "Each point gets its own estimate, or a plain 'no estimate' when no sensor is near");
  await page.getByRole("button", { name: "Show the whole city" }).click();
  await page.getByRole("button", { name: "Close" }).click();

  await postReport(request, "Clouds of dust from the building site on the ridge road", 0.082, 0.118);
  await caption(page, "Reports are untrusted text: they can only ever be labelled, never obeyed");

  await caption(page, "Now watching for a pollution spike in the sensor data...", 1000);
  const spike = page
    .locator("ol.feed li:not(.cleared)", { hasText: /sensor s-/, hasNotText: /resident report/ })
    .first();
  await expect(spike).toBeVisible();
  await spike.locator("button").first().click();
  await caption(page, "A spike across several sensors becomes one sensor alert");
  await shot(page, "04-sensor-spike");

  await caption(page, "Filters hide categories or raise the minimum severity", 1500);
  await page.getByLabel("Other", { exact: true }).uncheck();
  await caption(page, "Unticking 'Other' hides the sensor-only alerts");
  await page.getByLabel("Other", { exact: true }).check();
  await page.getByLabel(/Minimum severity/).selectOption("severe");
  await caption(page, "Minimum severity 'Severe' keeps only the worst ones");
  await page.getByLabel(/Minimum severity/).selectOption("low");

  await caption(page, "When the sensors recover, the alert is cleared and hidden", 1000);
  await page.getByLabel("Show cleared alerts").check();
  await expect(page.locator("ol.feed li.cleared").first()).toBeVisible();
  await caption(page, "Tick 'Show cleared alerts' to see them again");
  await shot(page, "05-cleared");

  await caption(page, "A Go broker, a Python AI service and a React dashboard, all tested in CI", 4000);
  expect(problems).toEqual([]);
});
