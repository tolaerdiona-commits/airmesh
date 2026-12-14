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
