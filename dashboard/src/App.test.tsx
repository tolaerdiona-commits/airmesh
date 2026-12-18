import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Dashboard } from "./App";
import { alert, sensor } from "./fixtures";
import { applyMessage, emptyState } from "./store";

afterEach(cleanup);

function stateWith(alerts = [alert()]) {
  return applyMessage(emptyState, { type: "snapshot", sensors: [sensor()], alerts });
}

describe("Dashboard", () => {
  it("shows the connection status", () => {
    render(<Dashboard state={emptyState} status="reconnecting" />);
    expect(screen.getByRole("status").textContent).toContain("Reconnecting");
  });

  it("renders report text as text, never as HTML", () => {
    const evil = '<img src=x onerror="alert(1)"> Smoke';
    const { container } = render(
      <Dashboard state={stateWith([alert({ summary: evil })])} status="live" />,
    );
    expect(screen.getByText(evil, { exact: false })).toBeTruthy();
    // The only images are the map tiles, never one from report text.
    const imgs = [...container.querySelectorAll("img")];
    expect(imgs.filter((i) => !i.closest(".map-tiles"))).toHaveLength(0);
    expect(imgs.every((i) => i.src.startsWith("https://tile.openstreetmap.org/"))).toBe(true);
  });

  it("filters by category and minimum severity", () => {
    const state = stateWith([
      alert({ id: "a-1", title: "Smoke alert", category: "smoke", severity: "high" }),
      alert({ id: "a-2", title: "Dust alert", category: "dust", severity: "low" }),
    ]);
    render(<Dashboard state={state} status="live" />);
    const feed = screen.getByRole("list", { name: "Alerts" });
    expect(within(feed).getAllByRole("listitem")).toHaveLength(2);

    fireEvent.click(screen.getByLabelText("Smoke"));
    expect(within(feed).queryByText("Smoke alert")).toBeNull();
    fireEvent.click(screen.getByLabelText("Smoke"));

    fireEvent.change(screen.getByLabelText(/Minimum severity/), { target: { value: "high" } });
    expect(within(feed).queryByText("Dust alert")).toBeNull();
    expect(within(feed).getByText("Smoke alert")).toBeTruthy();
  });

  it("hides cleared alerts until asked", () => {
    const state = stateWith([
      alert({ id: "a-1", title: "Smoke alert" }),
      alert({ id: "a-2", title: "Old spike", status: "cleared" }),
    ]);
    render(<Dashboard state={state} status="live" />);
    const feed = screen.getByRole("list", { name: "Alerts" });
    expect(within(feed).queryByText("Old spike")).toBeNull();
    expect(document.querySelectorAll(".alert-marker")).toHaveLength(1);

    fireEvent.click(screen.getByLabelText("Show cleared alerts"));
    expect(within(feed).getByText("Old spike")).toBeTruthy();
    expect(within(feed).getByText("Cleared")).toBeTruthy();
    expect(document.querySelectorAll(".alert-marker.cleared")).toHaveLength(1);
  });

  it("selects an alert from the feed and the map", () => {
    render(<Dashboard state={stateWith()} status="live" />);
    const button = screen.getByRole("button", { pressed: false });
    fireEvent.click(button);
    expect(screen.getByRole("button", { pressed: true })).toBeTruthy();
    expect(document.querySelector(".alert-marker.selected")).not.toBeNull();
  });

  it("draws one dot per sensor", () => {
    render(<Dashboard state={stateWith()} status="live" />);
    expect(document.querySelectorAll("circle.sensor")).toHaveLength(1);
  });
});

describe("Map search", () => {
  it("shows the estimated air at a searched place", () => {
    const state = applyMessage(emptyState, {
      type: "snapshot",
      sensors: [
        sensor({
          sensor: "sc-4242",
          lat: 41.3281,
          lon: 19.8195,
          aqi: 130,
          category: "unhealthy_sensitive",
          source: "sensor.community",
        }),
      ],
      alerts: [],
    });
    render(<Dashboard state={state} status="live" />);
    const box = screen.getByRole("combobox", { name: "Search a place in Tirana" });
    fireEvent.change(box, { target: { value: "skander" } });
    fireEvent.mouseDown(screen.getByRole("option", { name: /Skanderbeg Square/ }));

    const card = screen.getByRole("region", { name: "Air at Skanderbeg Square" });
    expect(within(card).getByTestId("place-aqi").textContent).toBe("130");
    expect(within(card).getByText(/Unhealthy for sensitive groups/)).toBeTruthy();
    expect(within(card).getByText(/Nearest sensor sc-4242 \(Sensor.Community\)/)).toBeTruthy();
    expect(within(card).getByTestId("place-basis").textContent).toMatch(/^Estimated from 1 sensor within/);
    expect(document.querySelector(".place-pin")).not.toBeNull();
    expect(screen.getByTestId("data-mode").textContent).toBe("Live data for Tirana");

    fireEvent.click(within(card).getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("region", { name: "Air at Skanderbeg Square" })).toBeNull();
  });

  it("chooses the highlighted result with the keyboard", () => {
    render(<Dashboard state={stateWith()} status="live" />);
    const box = screen.getByRole("combobox", { name: "Search a place in Tirana" });
    fireEvent.change(box, { target: { value: "square" } });
    fireEvent.keyDown(box, { key: "ArrowDown" });
    const active = screen.getAllByRole("option").find((o) => o.getAttribute("aria-selected") === "true");
    fireEvent.keyDown(box, { key: "Enter" });
    const name = active?.firstChild?.textContent ?? "";
    expect(name).toBe("Skanderbeg Square");
    expect(screen.getByRole("region", { name: `Air at ${name}` })).toBeTruthy();
  });

  it("uses the model where no sensor is near, and says it is not a measurement", () => {
    const state = applyMessage(emptyState, {
      type: "snapshot",
      sensors: [sensor({ sensor: "om-r1c2", lat: 41.33, lon: 19.84, aqi: 61, kind: "model", source: "open-meteo" })],
      alerts: [],
    });
    render(<Dashboard state={state} status="live" />);
    const box = screen.getByRole("combobox", { name: "Search a place in Tirana" });
    fireEvent.change(box, { target: { value: "farka" } });
    fireEvent.mouseDown(screen.getByRole("option", { name: /Farka Lake/ }));
    const card = screen.getByRole("region", { name: "Air at Farka Lake" });
    expect(within(card).getByTestId("place-aqi").textContent).toBe("61");
    expect(within(card).getByTestId("place-basis").textContent).toMatch(/CAMS model.*not a measurement/);
    expect(document.querySelectorAll("rect.model-point")).toHaveLength(1);
    expect(document.querySelectorAll("circle.sensor")).toHaveLength(0);
  });

  it("says plainly when nothing is near enough to estimate", () => {
    render(<Dashboard state={emptyState} status="live" />);
    const box = screen.getByRole("combobox", { name: "Search a place in Tirana" });
    fireEvent.change(box, { target: { value: "Allias" } });
    fireEvent.mouseDown(screen.getByRole("option", { name: /^Allias/ }));
    expect(screen.getByText(/no estimate/)).toBeTruthy();
  });

  it("searches OpenStreetMap through the gateway only when asked", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        calls.push(url);
        return new Response(
          JSON.stringify({
            online: true,
            places: [{ name: "Rruga e Kavajës", kind: "road", lat: 41.3255, lon: 19.805, source: "openstreetmap" }],
          }),
          { status: 200 },
        );
      }),
    );
    try {
      render(<Dashboard state={emptyState} status="live" />);
      const box = screen.getByRole("combobox", { name: "Search a place in Tirana" });
      fireEvent.change(box, { target: { value: "Rruga e Kav" } });
      expect(calls).toHaveLength(0); // typing never asks OpenStreetMap
      expect(screen.getByRole("option", { name: /Search OpenStreetMap for “Rruga e Kav”/ })).toBeTruthy();
      fireEvent.keyDown(box, { key: "Enter" });
      expect(calls).toEqual(["http://localhost:8080/api/v1/places?q=Rruga%20e%20Kav"]);
      fireEvent.mouseDown(await screen.findByRole("option", { name: /Rruga e Kavajës/ }));
      const card = screen.getByRole("region", { name: "Air at Rruga e Kavajës" });
      expect(within(card).getByText("Road in Tirana, from OpenStreetMap")).toBeTruthy();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("says simulated data is simulated", () => {
    render(<Dashboard state={stateWith()} status="live" />);
    expect(screen.getByTestId("data-mode").textContent).toBe("Simulated data");
    expect(screen.getByText(/Simulated sensors placed over Tirana, not real measurements/)).toBeTruthy();
  });

  it("turns the sensor dots off and on", () => {
    render(<Dashboard state={stateWith()} status="live" />);
    fireEvent.click(screen.getByLabelText("Sensors"));
    expect(document.querySelectorAll("circle.sensor")).toHaveLength(0);
    fireEvent.click(screen.getByLabelText("Sensors"));
    expect(document.querySelectorAll("circle.sensor")).toHaveLength(1);
  });
});

describe("Air right now", () => {
  it("shows the middle AQI of the measuring sensors with plain advice", () => {
    const state = applyMessage(emptyState, {
      type: "snapshot",
      sensors: [
        sensor({ sensor: "sc-1", aqi: 40, category: "good", source: "sensor.community" }),
        sensor({ sensor: "sc-2", aqi: 45, category: "good", source: "sensor.community" }),
        sensor({ sensor: "sc-3", aqi: 160, category: "unhealthy", source: "sensor.community" }),
        sensor({ sensor: "om-r0c0", aqi: 300, category: "very_unhealthy", source: "open-meteo", kind: "model" }),
      ],
      alerts: [],
    });
    render(<Dashboard state={state} status="live" />);
    const box = screen.getByRole("region", { name: "Air in Tirana now" });
    expect(within(box).getByTestId("city-aqi").textContent).toBe("45");
    expect(within(box).getByText("Good")).toBeTruthy();
    expect(within(box).getByText("A good day to be outside.")).toBeTruthy();
    expect(within(box).getByText(/Middle value of 3 sensors/)).toBeTruthy();
  });

  it("falls back to the model, says so, and waits when there is nothing", () => {
    const state = applyMessage(emptyState, {
      type: "snapshot",
      sensors: [sensor({ sensor: "om-r0c0", aqi: 80, category: "moderate", source: "open-meteo", kind: "model" })],
      alerts: [],
    });
    const { unmount } = render(<Dashboard state={state} status="live" />);
    expect(screen.getByText(/From the CAMS model, as no sensor is reporting/)).toBeTruthy();
    unmount();
    render(<Dashboard state={emptyState} status="live" />);
    expect(screen.getByText("Waiting for the first readings…")).toBeTruthy();
  });

  it("calls simulated sensors simulated", () => {
    render(<Dashboard state={stateWith()} status="live" />);
    expect(screen.getByText(/Middle value of 1 simulated sensor\./)).toBeTruthy();
  });
});
