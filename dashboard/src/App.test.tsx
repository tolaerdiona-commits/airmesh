import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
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
    expect(container.querySelector("img")).toBeNull();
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
      sensors: [sensor({ sensor: "s-0042", lat: 0.05, lon: 0.041, aqi: 130, category: "unhealthy_sensitive" })],
      alerts: [],
    });
    render(<Dashboard state={state} status="live" />);
    const box = screen.getByRole("combobox", { name: "Search a place" });
    fireEvent.change(box, { target: { value: "old mi" } });
    const option = screen.getByRole("option", { name: /Old Mill/ });
    fireEvent.mouseDown(option);

    const card = screen.getByRole("region", { name: "Air at Old Mill" });
    expect(within(card).getByTestId("place-aqi").textContent).toBe("130");
    expect(within(card).getByText(/Unhealthy for sensitive groups/)).toBeTruthy();
    expect(within(card).getByText(/Nearest sensor s-0042/)).toBeTruthy();
    expect(document.querySelector(".place-pin")).not.toBeNull();

    fireEvent.click(within(card).getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("region", { name: "Air at Old Mill" })).toBeNull();
  });

  it("chooses the highlighted result with the keyboard", () => {
    render(<Dashboard state={stateWith()} status="live" />);
    const box = screen.getByRole("combobox", { name: "Search a place" });
    fireEvent.change(box, { target: { value: "harbour" } });
    fireEvent.keyDown(box, { key: "ArrowDown" });
    const active = screen.getAllByRole("option").find((o) => o.getAttribute("aria-selected") === "true");
    fireEvent.keyDown(box, { key: "Enter" });
    const name = active?.firstChild?.textContent ?? "";
    expect(screen.getByRole("region", { name: `Air at ${name}` })).toBeTruthy();
  });

  it("says plainly when no sensor is near enough to estimate", () => {
    render(<Dashboard state={emptyState} status="live" />);
    const box = screen.getByRole("combobox", { name: "Search a place" });
    fireEvent.change(box, { target: { value: "Ferry" } });
    fireEvent.mouseDown(screen.getByRole("option", { name: /Ferry Terminal/ }));
    expect(screen.getByText(/no estimate/)).toBeTruthy();
  });

  it("tells the user when nothing matches", () => {
    render(<Dashboard state={emptyState} status="live" />);
    fireEvent.change(screen.getByRole("combobox", { name: "Search a place" }), {
      target: { value: "Tirana" },
    });
    expect(screen.getByText("No place by that name in this city")).toBeTruthy();
  });

  it("turns the sensor dots off and on", () => {
    render(<Dashboard state={stateWith()} status="live" />);
    fireEvent.click(screen.getByLabelText("Sensors"));
    expect(document.querySelectorAll("circle.sensor")).toHaveLength(0);
    fireEvent.click(screen.getByLabelText("Sensors"));
    expect(document.querySelectorAll("circle.sensor")).toHaveLength(1);
  });
});
