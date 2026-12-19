'use client';

export interface GatewayWsEvent {
  event: string;
  chain?: string;
  network: string;
  merchant_id?: string;
  wallet_id?: string;
  invoice_id?: string;
  seq: number;
  timestamp: string;
  data: Record<string, unknown>;
}

export function connectGatewayWebSocket(options: {
  onEvent: (evt: GatewayWsEvent) => void;
  onStatusChange: (connected: boolean) => void;
}): () => void {
  let closed = false;
  let ws: WebSocket | null = null;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;
  let pingTimer: ReturnType<typeof setInterval> | null = null;

  const connect = () => {
    if (closed || typeof window === 'undefined') return;
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const url = `${proto}//${window.location.host}/api/v1/ws`;
    ws = new WebSocket(url);

    ws.onopen = () => {
      options.onStatusChange(true);
      pingTimer = setInterval(() => {
        if (ws?.readyState === WebSocket.OPEN) {
          ws.send(JSON.stringify({ type: 'ping' }));
        }
      }, 25_000);
    };

    ws.onmessage = (msg) => {
      try {
        const parsed = JSON.parse(String(msg.data)) as GatewayWsEvent;
        if (parsed.event) {
          options.onEvent(parsed);
        }
      } catch {
        // ignore non-event frames
      }
    };

    ws.onclose = () => {
      options.onStatusChange(false);
      if (pingTimer) clearInterval(pingTimer);
      if (!closed) {
        retryTimer = setTimeout(connect, 2500);
      }
    };

    ws.onerror = () => {
      ws?.close();
    };
  };

  connect();

  return () => {
    closed = true;
    if (retryTimer) clearTimeout(retryTimer);
    if (pingTimer) clearInterval(pingTimer);
    ws?.close();
  };
}
