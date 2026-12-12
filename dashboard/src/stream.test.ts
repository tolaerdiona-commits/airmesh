import { describe, expect, it } from "vitest";
import { alert } from "./fixtures";
import { LiveStream, streamUrl, type Status } from "./stream";
import type { ServerMessage } from "./types";

function at<T>(list: T[], i: number): T {
  const v = list[i];
  if (v === undefined) throw new Error(`no item ${i}`);
  return v;
}

class FakeSocket {
  onopen: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  closed = false;
  constructor(public url: string) {}
  close() {
    this.closed = true;
  }
  open() {
    this.onopen?.(new Event("open"));
  }
  message(data: unknown) {
    this.onmessage?.(new MessageEvent("message", { data }));
  }
  drop() {
    this.onclose?.(new CloseEvent("close"));
  }
}

function setup() {
  const sockets: FakeSocket[] = [];
  const timers: { fn: () => void; ms: number }[] = [];
  const statuses: Status[] = [];
  const messages: ServerMessage[] = [];
  let invalid = 0;
  const stream = new LiveStream({
    url: "ws://gw/api/v1/stream",
    onMessage: (m) => messages.push(m),
    onStatus: (s) => statuses.push(s),
    onInvalid: () => invalid++,
    makeSocket: (url) => {
      const s = new FakeSocket(url);
      sockets.push(s);
      return s;
    },
    random: () => 0.5,
    setTimer: (fn, ms) => timers.push({ fn, ms }),
    clearTimer: () => undefined,
  });
  return { stream, sockets, timers, statuses, messages, invalid: () => invalid };
}

describe("LiveStream", () => {
  it("reports status and passes valid messages on", () => {
    const t = setup();
    t.stream.start();
    at(t.sockets, 0).open();
    at(t.sockets, 0).message(JSON.stringify({ type: "alert", alert: alert() }));
    at(t.sockets, 0).message("<script>alert(1)</script>");
    expect(t.statuses).toEqual(["connecting", "live"]);
    expect(t.messages).toHaveLength(1);
    expect(t.invalid()).toBe(1);
  });

  it("reconnects with growing delays and resets after success", () => {
    const t = setup();
    t.stream.start();
    at(t.sockets, 0).drop();
    expect(t.statuses.at(-1)).toBe("reconnecting");
    at(t.timers, 0).fn();
    at(t.sockets, 1).drop();
    expect(at(t.timers, 1).ms).toBeGreaterThan(at(t.timers, 0).ms);
    at(t.timers, 1).fn();
    at(t.sockets, 2).open();
    expect(t.statuses.at(-1)).toBe("live");
    at(t.sockets, 2).drop();
    expect(at(t.timers, 2).ms).toBe(at(t.timers, 0).ms);
  });

  it("caps the delay", () => {
    const t = setup();
    expect(t.stream.delayFor(50)).toBeLessThanOrEqual(15000);
  });

  it("stops cleanly", () => {
    const t = setup();
    t.stream.start();
    t.stream.stop();
    expect(at(t.sockets, 0).closed).toBe(true);
    expect(t.statuses.at(-1)).toBe("closed");
    at(t.sockets, 0).drop();
    expect(t.timers).toHaveLength(0);
  });
});

describe("streamUrl", () => {
  it("maps http to ws and https to wss", () => {
    expect(streamUrl("http://localhost:8080")).toBe("ws://localhost:8080/api/v1/stream");
    expect(streamUrl("https://air.example")).toBe("wss://air.example/api/v1/stream");
    expect(() => streamUrl("javascript:alert(1)")).toThrow();
  });
});
