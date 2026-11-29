// A forwarding HTTP proxy the suite's configurator downloads through
// (HTTPS_PROXY). It counts the bytes that come from the network, so the run
// can hold itself to its download budget, and it can slow downloads down so
// a running job stays running long enough to be cancelled.
import http from 'node:http';
import net from 'node:net';

export class CountingProxy {
  received = 0;
  byHost: Record<string, number> = {};
  // Bytes per second from upstream; 0 is full speed.
  rate = 0;
  private server = http.createServer((req, res) => this.forward(req, res));
  private sockets = new Set<net.Socket>();

  constructor() {
    this.server.on('connect', (req, client: net.Socket, head) => this.tunnel(req, client, head));
    this.server.on('connection', (s) => this.track(s));
  }

  async start(): Promise<string> {
    await new Promise<void>((resolve) => this.server.listen(0, '127.0.0.1', resolve));
    const { port } = this.server.address() as net.AddressInfo;
    return `http://127.0.0.1:${port}`;
  }

  async stop(): Promise<void> {
    for (const s of this.sockets) s.destroy();
    await new Promise<void>((resolve) => this.server.close(() => resolve()));
  }

  private count(host: string, n: number) {
    this.received += n;
    this.byHost[host] = (this.byHost[host] ?? 0) + n;
  }

  private track(s: net.Socket) {
    this.sockets.add(s);
    s.on('close', () => this.sockets.delete(s));
  }

  // pump copies upstream to client, counting and, when slowed, pausing
  // upstream for as long as the chunk takes at the current rate.
  private pump(upstream: net.Socket, client: net.Socket, host: string) {
    upstream.on('data', (chunk: Buffer) => {
      this.count(host, chunk.length);
      client.write(chunk);
      if (this.rate > 0) {
        upstream.pause();
        setTimeout(() => upstream.resume(), (chunk.length / this.rate) * 1000);
      }
    });
    upstream.on('end', () => client.end());
  }

  private tunnel(req: http.IncomingMessage, client: net.Socket, head: Buffer) {
    const [host, port] = (req.url ?? '').split(':');
    const upstream = net.connect(Number(port) || 443, host, () => {
      client.write('HTTP/1.1 200 Connection Established\r\n\r\n');
      if (head.length) upstream.write(head);
      client.pipe(upstream);
      this.pump(upstream, client, host);
    });
    this.track(upstream);
    upstream.on('error', () => client.destroy());
    client.on('error', () => upstream.destroy());
  }

  private forward(req: http.IncomingMessage, res: http.ServerResponse) {
    const url = new URL(req.url ?? '');
    const upstream = http.request(url, { method: req.method, headers: req.headers }, (answer) => {
      res.writeHead(answer.statusCode ?? 502, answer.headers);
      answer.on('data', (chunk: Buffer) => this.count(url.host, chunk.length));
      answer.pipe(res);
    });
    upstream.on('error', () => res.destroy());
    req.pipe(upstream);
  }
}
