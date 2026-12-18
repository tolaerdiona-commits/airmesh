// A short tour of AirMesh on a phone-sized screen with touch, recorded as a
// video with two screenshots. Uses whatever data the stack is running.
import { expect, test, type Page } from "@playwright/test";
import { watchPage } from "../e2e/helpers";

const OUT = process.env.AIRMESH_DEMO_OUT ?? "/tmp/airmesh-demo";

async function shot(page: Page, name: string) {
  await page.screenshot({ path: `${OUT}/${name}.png` });
}

test("AirMesh on a phone", async ({ page }) => {
  const problems = watchPage(page);
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  await expect(page.locator("svg.map circle.sensor, svg.map rect.model-point").first()).toBeVisible();
  // The page fits the screen: nothing scrolls sideways.
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(0);
  await page.waitForTimeout(2500);
  await shot(page, "06-phone-map");

  const search = page.getByRole("combobox", { name: "Search a place in Tirana" });
  await search.tap();
  await search.pressSequentially("pyramid", { delay: 110 });
  await page.waitForTimeout(700);
  await page.getByRole("option", { name: /^Pyramid of Tirana/ }).tap();
  const card = page.getByRole("region", { name: "Air at Pyramid of Tirana" });
  await expect(card).toBeVisible();
  await page.waitForTimeout(1500);

  // Tap a point on the map, then scroll down to its card.
  const map = page.locator(".map-frame");
  const box = await map.boundingBox();
  if (!box) throw new Error("map not laid out");
  await page.touchscreen.tap(box.x + box.width * 0.3, box.y + box.height * 0.7);
  const point = page.getByRole("region", { name: "Air at Point on the map" });
  await expect(point).toBeVisible();
  await page.waitForTimeout(800);
  await page.getByRole("region", { name: "Air in Tirana now" }).scrollIntoViewIfNeeded();
  await page.waitForTimeout(1500);
  await shot(page, "07-phone-place");
  await page.mouse.wheel(0, 600);
  await page.waitForTimeout(2000);
  expect(problems).toEqual([]);
});
