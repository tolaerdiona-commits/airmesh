import { parseMessage } from "./validate";
import type { ServerMessage } from "./types";

export type Status = "connecting" | "live" | "reconnecting" | "closed";

type SocketLike = Pick<WebSocket, "close"> & {
  onopen: ((ev: Event) => void) | null;
  onclose: ((ev: CloseEvent) => void) | null;
  onerror: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
};

export interface StreamOptions {
  url: string;
  onMessage: (m: ServerMessage) => void;
  onStatus: (s: Status) => void;
  onInvalid?: () => void;
  makeSocket?: (url: string) => SocketLike;
  minDelayMs?: number;
  maxDelayMs?: number;
  random?: () => number;
  setTimer?: (fn: () => void, ms: number) => unknown;
  clearTimer?: (t: unknown) => void;
}

/**
 * A WebSocket that reconnects with capped, jittered backoff. Each new
 * connection starts with a fresh snapshot from the gateway, so nothing has to
 * be replayed on the client side.
 */
export class LiveStream {
  private socket: SocketLike | null = null;
  private timer: unknown = null;
  private attempt = 0;
  private stopped = false;
  private readonly o: Required<Omit<StreamOptions, "onInvalid">> & Pick<StreamOptions, "onInvalid">;

  constructor(opts: StreamOptions) {
    this.o = {
      makeSocket: (url) => new WebSocket(url),
      minDelayMs: 500,
      maxDelayMs: 15000,
      random: Math.random,
      setTimer: (fn, ms) => setTimeout(fn, ms),
      clearTimer: (t) => clearTimeout(t as ReturnType<typeof setTimeout>),
      ...opts,
    };
  }

  start(): void {
    this.stopped = false;
    this.connect(false);
  }

  stop(): void {
    this.stopped = true;
    if (this.timer !== null) this.o.clearTimer(this.timer);
    this.timer = null;
    const s = this.socket;
    this.socket = null;
    if (s) {
      s.onopen = s.onclose = s.onerror = s.onmessage = null;
      s.close(1000, "page closed");
    }
    this.o.onStatus("closed");
  }

  private connect(retry: boolean): void {
    this.o.onStatus(retry ? "reconnecting" : "connecting");
    let s: SocketLike;
    try {
      s = this.o.makeSocket(this.o.url);
    } catch {
      this.schedule();
      return;
    }
    this.socket = s;
    s.onopen = () => {
      this.attempt = 0;
      this.o.onStatus("live");
    };
    s.onmessage = (ev) => {
      const m = parseMessage(ev.data);
      if (m) this.o.onMessage(m);
      else this.o.onInvalid?.();
    };
    s.onerror = () => {
      // onclose follows and handles the retry.
    };
    s.onclose = () => {
      if (this.socket !== s) return;
      this.socket = null;
      this.schedule();
    };
  }

  /** The delay before reconnect attempt number ``attempt`` (1-based). */
  delayFor(attempt: number): number {
    const cap = Math.min(this.o.maxDelayMs, this.o.minDelayMs * 2 ** Math.min(attempt - 1, 10));
    return cap / 2 + this.o.random() * (cap / 2);
  }

  private schedule(): void {
    if (this.stopped) return;
    this.attempt += 1;
    this.o.onStatus("reconnecting");
    this.timer = this.o.setTimer(() => {
      this.timer = null;
      if (!this.stopped) this.connect(true);
    }, this.delayFor(this.attempt));
  }
}

/** ws:// or wss:// URL of the gateway stream for an http(s) gateway URL. */
export function streamUrl(gateway: string): string {
  const u = new URL("/api/v1/stream", gateway);
  if (u.protocol !== "http:" && u.protocol !== "https:") {
    throw new Error("gateway URL must be http or https");
  }
  u.protocol = u.protocol === "https:" ? "wss:" : "ws:";
  return u.toString();
}
