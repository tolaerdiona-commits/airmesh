import { useEffect, useReducer, useState } from "react";
import { applyMessage, emptyState, type LiveState } from "./store";
import { LiveStream, streamUrl, type Status } from "./stream";
import type { ServerMessage } from "./types";

export function useLive(gateway: string): { state: LiveState; status: Status } {
  const [state, dispatch] = useReducer(
    (s: LiveState, m: ServerMessage) => applyMessage(s, m),
    emptyState,
  );
  const [status, setStatus] = useState<Status>("connecting");

  useEffect(() => {
    const stream = new LiveStream({
      url: streamUrl(gateway),
      onMessage: dispatch,
      onStatus: setStatus,
    });
    stream.start();
    return () => stream.stop();
  }, [gateway]);

  return { state, status };
}
