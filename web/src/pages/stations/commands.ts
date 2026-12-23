// The commands that connect a Station with a join code, built from the installation's address and the Organization's slug. The
// commands never hold the code: both read it from standard input, so it is in no shell history and no process list.

/** The labels of a join code as typed: words split by commas or spaces. */
const labelPattern = /^[a-z0-9][a-z0-9._=-]{0,62}$/;
const mostLabels = 32;

/** The most Stations one code may let in, as the contract allows. */
const mostUses = 1000;

/** The lifetimes offered for a code, in seconds, all within the contract's one minute to seven days. */
export const lifetimes = [
  { value: "900", label: "15 minutes" },
  { value: "3600", label: "1 hour" },
  { value: "86400", label: "1 day" },
  { value: "604800", label: "7 days" },
] as const;

/** parseLabels reads the labels typed, or says what is wrong with them. */
export function parseLabels(text: string): { readonly labels: readonly string[] } | { readonly error: string } {
  const labels = [...new Set(text.split(/[\s,]+/).filter((l) => l !== ""))];
  if (labels.length > mostLabels) {
    return { error: `At most ${mostLabels} labels.` };
  }
  const bad = labels.find((l) => !labelPattern.test(l));
  if (bad !== undefined) {
    return {
      error: `"${bad}" is not a label: lower-case letters, digits, dots, underscores, dashes and equals signs, at most 63 characters.`,
    };
  }
  return { labels };
}

/** parseUses reads how many Stations may use the code, or says what is wrong. */
export function parseUses(text: string): { readonly uses: number } | { readonly error: string } {
  const n = Number(text.trim());
  if (!/^\d+$/.test(text.trim()) || n < 1 || n > mostUses) {
    return { error: `A whole number from 1 to ${mostUses}.` };
  }
  return { uses: n };
}

/** machineCommands are the two steps to connect a Station on one machine. The code is typed or pasted when `join` reads it. */
export function machineCommands(server: string, slug: string): { readonly join: string; readonly run: string } {
  return {
    join: [
      "station join \\",
      "  --state-dir ~/launchway-station \\",
      `  --server ${server} \\`,
      `  --organization ${slug} \\`,
      "  --join-code-file -",
    ].join("\n"),
    run: [
      "station run \\",
      "  --state-dir ~/launchway-station \\",
      "  --executor container --runtime podman \\",
      '  --socket "$XDG_RUNTIME_DIR/podman/podman.sock" \\',
      '  --work-dir "$HOME/launchway-station/work" \\',
      "  --git /usr/bin/git --no-secrets",
    ].join("\n"),
  };
}

/** clusterCommands are the line that keeps the code in a Secret of the cluster and the chart values that use it: the minimal block
 * of docs/guide/install-on-kubernetes.md that renders. What this page cannot know is a placeholder in angle brackets. */
export function clusterCommands(server: string, slug: string): { readonly secret: string; readonly values: string } {
  return {
    secret: "kubectl -n <namespace> create secret generic station-join --from-file=join-code=/dev/stdin",
    values: [
      "station:",
      "  enabled: true",
      "  image: <station-image>@sha256:<digest>",
      "  helperImage: <helper-image>:<tag>@sha256:<digest>",
      `  server: {url: ${server}, organization: ${slug}}`,
      "  join: {enabled: true, codeSecret: {name: station-join, key: join-code}}",
      "  executor:",
      "    kubernetes:",
      "      enabled: true",
      "      namespace: <step-namespace>",
      "      stepNetwork:",
      "        egress:",
      "          - peers: [{cidr: <address-of-what-steps-reach>/32}]",
      "            ports: [{port: 443, protocol: TCP}]",
      "  networkPolicy:",
      "    serverPeers: [{namespace: <ingress-namespace>}]",
      "    apiPeers: [{cidr: <address-of-the-cluster-api>/32}]",
    ].join("\n"),
  };
}

/** The oldest git the Station runs against (station/git MinVersion). */
export const minGit = "2.55.1";
