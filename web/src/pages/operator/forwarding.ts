/** How the server read one request. */
export type Reading = {
  readonly client: string;
  readonly peer: string;
  readonly forwarded_for: readonly string[];
  readonly proxies: number;
};

/** judgeForwarding says whether a request sent with a made-up forwarded address was read rightly. usual is the address the
 * server took this browser to be without it. The entries after the made-up one are what the proxies on the way added: as many
 * must be named as added one, which also finds a public proxy named where only its platform's programs would be read past. */
export function judgeForwarding(usual: string, forged: string, reading: Reading): string {
  if (reading.client === forged || reading.client !== usual) {
    return "Wrong: a made-up address changed who the server takes you to be. Anyone can name their own address.";
  }
  const at = reading.forwarded_for.indexOf(forged);
  const added = reading.forwarded_for.length - (at + 1);
  if (added === 0) {
    return reading.proxies === 0
      ? "No proxy is in front and none is named: each caller counts as itself."
      : "Wrong: proxies are named and none added an address on this way. Check which address you opened.";
  }
  if (reading.client === reading.peer) {
    return "Wrong: you are taken to be the proxy that connects. Name its network first.";
  }
  if (added < reading.proxies) {
    return "Wrong: more proxies are named than added an address. Someone on the outer proxy's platform can name their own.";
  }
  if (added > reading.proxies) {
    return "Wrong: fewer proxies are named than added an address. Visitors are counted as a proxy.";
  }
  return "Right: the made-up address was not believed, and each proxy on the way is named.";
}
