// Stands in for the server on a development build (VITE_SAMPLE_DATA=1): a person signed in to an Organization, with the
// repositories, pipelines, runs, Stations and members that Home reads, answered in the contract's shapes. Every other request
// goes to the real server. It is never part of a production build.
import { memberSession } from "../access/memberSession.ts";

const slug = "acme";
const memberId = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a64";
const organizationId = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b";
const minute = 60_000;

function ago(minutes: number): string {
  return new Date(Date.now() - minutes * minute).toISOString();
}

function id(n: number): string {
  return `0190a1b2-c3d4-7e5f-8a9b-${String(n).padStart(12, "0")}`;
}

const repositoryNames: readonly (readonly [string, number])[] = [
  ["identity", 25],
  ["delivery-config", 180],
  ["checkout", 1440],
  ["catalog", 60],
  ["reports-console", 4320],
  ["checkout-api", 1500],
  ["identity-ops", 3000],
  ["delivery-docs", 600],
];

const repositories = repositoryNames.map(([name, minutes], i) => ({
  id: id(100 + i),
  name,
  visibility: "private",
  default_branch: "main",
  git_server: id(1),
  archived: false,
  created_at: ago(90_000),
  updated_at: ago(minutes),
}));

const pipelineNames = ["identity", "delivery", "checkout", "catalog", "reports-console"];

const pipelines = pipelineNames.map((name, i) => ({
  id: id(200 + i),
  name: `${name}-build`,
  repository_url: `https://git.example.com/${slug}/${name}.git`,
  default_branch: "main",
  definition_path: ".launchway/pipeline.yaml",
  settings: {},
  archived: false,
  created_at: ago(80_000),
  updated_at: ago(500),
}));

function flight(pipeline: number, n: number, status: string, minutes: number, seconds: number, ref = "main") {
  const created = ago(minutes);
  const finished = status === "running" ? undefined : ago(minutes - seconds / 60);
  return {
    id: id(1000 + pipeline * 100 + n),
    pipeline_id: pipelines[pipeline]?.id,
    number: n,
    status,
    ref,
    commit:
      `${(0x73f64e2 + pipeline * 4099 + n * 131).toString(16).padStart(7, "0")}9c1a2b3d4e5f60718293a4b5c6d7e8f9`.slice(
        0,
        40,
      ),
    started_by: { kind: "person", id: memberId },
    cancel_requested: false,
    deadline: ago(-60),
    created_at: created,
    started_at: created,
    ...(finished === undefined ? {} : { finished_at: finished }),
  };
}

const flights: readonly (readonly ReturnType<typeof flight>[])[] = [
  [flight(0, 73, "succeeded", 25, 108), flight(0, 72, "succeeded", 2000, 112)],
  [flight(1, 412, "succeeded", 180, 662), flight(1, 411, "succeeded", 900, 640), flight(1, 410, "failed", 2600, 420)],
  [flight(2, 214, "running", 3, 0, "feature/saved-carts"), flight(2, 213, "succeeded", 1500, 250)],
  [flight(3, 98, "failed", 60, 190), flight(3, 97, "succeeded", 2900, 185)],
  [flight(4, 12, "succeeded", 4300, 151)],
];

const members = [
  { id: memberId, role: "owner", state: "active", origin: "first_owner", joined_at: ago(90_000) },
  { id: id(2), role: "viewer", state: "active", origin: "first_owner", joined_at: ago(40_000) },
];

const stations = [
  { id: id(300), pool: id(310), key_version: 1, labels: ["linux", "x64"], joined_at: ago(30_000) },
  { id: id(301), pool: id(310), key_version: 1, labels: ["linux", "arm64"], joined_at: ago(20_000) },
];

function json(status: number, body: unknown): Response {
  const problem = status >= 400;
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": problem ? "application/problem+json" : "application/json", "X-Request-Id": "sample" },
  });
}

function answer(method: string, path: string): Response | null {
  if (method !== "GET") {
    return null;
  }
  const base = `/v1/organizations/${slug}`;
  const routes: Readonly<Record<string, unknown>> = {
    "/v1/access/member/me": {
      member: memberId,
      organization: { id: organizationId, slug },
      role: "owner",
      session: id(3),
      authenticated_at: ago(30),
      proved_by: "passkey",
      passkeys: 2,
    },
    "/v1/access/member/identities": {
      identities: [
        {
          id: id(600),
          connection: id(610),
          name: "Example ID",
          issuer: "https://id.example.com/application/o/launchway/",
          state: "on",
          linked_at: ago(20_000),
        },
      ],
    },
    "/v1/access/member/sign-in/providers": {
      providers: [
        { connection: id(610), name: "Example ID" },
        { connection: id(611), name: "Partner ID" },
      ],
    },
    [`${base}/identity-connections`]: {
      connections: [
        {
          id: id(610),
          name: "Example ID",
          issuer: "https://id.example.com/application/o/launchway/",
          client_id: "launchway",
          return_address: `https://launchway.example.com/sign-in/return/${organizationId}/${id(610)}`,
          state: "on",
          created_at: ago(30_000),
          checked_at: ago(29_000),
        },
        {
          id: id(611),
          name: "Partner ID",
          issuer: "https://login.example.org/",
          client_id: "launchway-partner",
          return_address: `https://launchway.example.com/sign-in/return/${organizationId}/${id(611)}`,
          state: "off",
          created_at: ago(600),
        },
      ],
    },
    "/v1/access/member/ssh-keys": {
      keys: [
        {
          id: id(400),
          name: "laptop",
          type: "ssh-ed25519",
          fingerprint: "SHA256:3k9Qm2nVwq0yZc1uJ8dLx5aT7bRhP4sE6oWgFiYvNtA",
          created_at: ago(40_000),
          last_used_at: ago(120),
        },
        {
          id: id(401),
          name: "workstation",
          type: "ssh-ed25519",
          fingerprint: "SHA256:Hq7xT2LmZp9aV4cNb0sYd8eRu1WkGf3JiOhXyC6nBvE",
          created_at: ago(9_000),
        },
      ],
    },
    [`${base}/deploy-keys`]: {
      keys: [
        {
          id: id(500),
          name: "deploy tool",
          type: "ssh-ed25519",
          access: "read",
          fingerprint: "SHA256:Zx1Cv2Bn3Mq4Wp5Eo6Ru7Ti8Yu9Ia0SdFgHjKlMnOpQ",
          created_at: ago(20_000),
          last_used_at: ago(30),
          repositories: [id(100)],
          trashed_repositories: [],
        },
      ],
    },
    [`${base}/tokens`]: {
      items: [
        {
          id: id(600),
          name: "laptop",
          role: "owner",
          state: "live",
          created_at: ago(20_000),
          expires_at: ago(-60_000),
          last_used_at: ago(90),
        },
      ],
    },
    [`${base}/git/repositories`]: { items: repositories },
    [`${base}/pipelines`]: { items: pipelines },
    [`${base}/members`]: { items: members },
    [`${base}/station-pools`]: {
      items: [
        {
          id: id(310),
          name: "main",
          created_at: ago(30_000),
          limited: false,
          serves_repositories: [],
          serves_pipelines: [],
          serves_events: [],
          installs_allowed: true,
        },
      ],
    },
    [`${base}/station-pools/${id(310)}/stations`]: { items: stations },
  };
  pipelines.forEach((p, i) => {
    Object.assign(routes, { [`${base}/pipelines/${p.name}/flights`]: { items: flights[i] ?? [] } });
  });
  if (path === "/v1/access/me") {
    return json(401, {
      type: "urn:launchway:problem:unauthenticated",
      title: "unauthenticated",
      status: 401,
      code: "unauthenticated",
      request_id: "sample",
    });
  }
  const body = routes[path];
  return body === undefined ? null : json(200, body);
}

/** installSampleServer answers the operations Home reads, and a signed-in person, before the server is asked. */
export function installSampleServer(): void {
  const real = window.fetch.bind(window);
  window.fetch = (input, init) => {
    const url = new URL(
      typeof input === "string" ? input : input instanceof URL ? input.href : input.url,
      window.location.origin,
    );
    const sample = answer(init?.method ?? "GET", url.pathname);
    return sample === null ? real(input, init) : Promise.resolve(sample);
  };
  void memberSession.read();
}
