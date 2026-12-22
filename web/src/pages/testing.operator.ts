// For tests only: answers of the server for the operator's pages, in the contract's shapes.
import type { Reply } from "../api/testing.server.ts";

export const me = {
  operator: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60",
  session: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61",
  authenticated_at: "2026-01-02T03:04:05Z",
};

export const creation = {
  rp: { id: "example.test", name: "Test" },
  user: { id: "AQID", name: "operator", displayName: "Operator" },
  challenge: "3q2-7w",
  pubKeyCredParams: [{ type: "public-key", alg: -7 }],
  timeout: 60000,
  excludeCredentials: [],
  authenticatorSelection: { residentKey: "required", requireResidentKey: true, userVerification: "required" },
  attestation: "none",
};

export const requestOptions = {
  challenge: "3q2-7w",
  timeout: 60000,
  rpId: "example.test",
  allowCredentials: [],
  userVerification: "required",
};

const ceremony = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62";

const first = {
  id: "p1",
  algorithm: -7,
  aaguid: "00000000-0000-0000-0000-000000000000",
  backup_eligible: true,
  backed_up: true,
  created_at: "2026-01-02T03:04:05Z",
};
const second = {
  id: "p2",
  algorithm: -8,
  aaguid: "6c2b3f2e-5d1a-4f8e-9c3b-7a1d2e4f5a66",
  backup_eligible: true,
  backed_up: false,
  created_at: "2026-01-02T03:20:00Z",
  last_used_at: "2026-01-02T03:20:00Z",
};

export const passkeys = (n: 0 | 1 | 2): Reply => ({ status: 200, body: { passkeys: [first, second].slice(0, n) } });

const here = {
  id: "s1",
  current: true,
  authenticated_at: "2026-01-02T03:04:05Z",
  created_at: "2026-01-02T03:04:05Z",
  expires_at: "2026-01-02T15:04:05Z",
  last_seen_at: "2026-01-02T03:10:00Z",
};
const elsewhere = {
  id: "s2",
  current: false,
  authenticated_at: "2026-01-01T20:00:00Z",
  created_at: "2026-01-01T20:00:00Z",
  expires_at: "2026-01-02T08:00:00Z",
  last_seen_at: "2026-01-01T21:30:00Z",
};
const third = { ...elsewhere, id: "s3" };

export const sessions = (others: 0 | 1 | 2): Reply => ({
  status: 200,
  body: { sessions: [here, elsewhere, third].slice(0, others + 1) },
});

/** The answers of a signed-in operator's account page. */
export const account: Readonly<Record<string, Reply>> = {
  "GET /v1/access/me": { status: 200, body: me },
  "GET /v1/access/installation": {
    status: 200,
    body: {
      cell: "cell-1",
      operators: 1,
      request: {
        client: "203.0.113.5",
        peer: "10.0.0.1",
        forwarded_for: ["203.0.113.5"],
        rule: "one proxy",
        proxies: 1,
      },
    },
  },
  "GET /v1/access/passkeys": passkeys(2),
  "GET /v1/access/sessions": sessions(1),
};

export const stepUp: Readonly<Record<string, Reply>> = {
  "POST /v1/access/step-up/start": { status: 200, body: { ceremony, options: requestOptions } },
  "POST /v1/access/step-up/finish": { status: 204 },
};

export const addPasskey: Readonly<Record<string, Reply>> = {
  "POST /v1/access/passkeys/start": { status: 200, body: { ceremony, options: creation } },
  "POST /v1/access/passkeys/finish": { status: 201, body: { id: "p3" } },
};
