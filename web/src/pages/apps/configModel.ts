// What the Configuration and Feature toggles tabs work out for themselves. Pure functions, tested without a browser.

import type { ConfigChange, Delivered, SettingType } from "../../appConfigApi";

/** A value as text, the way a file holds it (a secret reference is shown as it is: it is a reference, not a secret). */
export function showSetting(v: unknown): string {
  if (v === undefined || v === null) return "";
  return typeof v === "string" ? v : JSON.stringify(v);
}

/** What a person typed, in the setting's type. Throws a message a person can read. */
export function parseSetting(type: SettingType, text: string): unknown {
  switch (type) {
    case "number": { const n = Number(text.trim()); if (text.trim() === "" || Number.isNaN(n)) throw new Error("a number is expected"); return n; }
    case "bool": { const t = text.trim().toLowerCase(); if (["true", "yes", "on", "1"].includes(t)) return true; if (["false", "no", "off", "0"].includes(t)) return false; throw new Error("true or false is expected"); }
    case "json": try { return JSON.parse(text); } catch { throw new Error("valid JSON is expected"); }
    default: return text;
  }
}

export interface DiffLine { kind: "same" | "add" | "del"; text: string }

/** A line diff of two values written as text, for the history: JSON is shown over several lines so a change is a line. */
export function diffLines(before: unknown, after: unknown): DiffLine[] {
  const lines = (v: unknown) => (v === undefined || v === null ? [] : (typeof v === "string" ? v : JSON.stringify(v, null, 2)).split("\n"));
  const a = lines(before), b = lines(after);
  const n = a.length, m = b.length;
  const lcs: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) lcs[i][j] = a[i] === b[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
  const out: DiffLine[] = [];
  let i = 0, j = 0;
  while (i < n && j < m) {
    if (a[i] === b[j]) { out.push({ kind: "same", text: a[i] }); i++; j++; }
    else if (lcs[i + 1][j] >= lcs[i][j + 1]) out.push({ kind: "del", text: a[i++] });
    else out.push({ kind: "add", text: b[j++] });
  }
  while (i < n) out.push({ kind: "del", text: a[i++] });
  while (j < m) out.push({ kind: "add", text: b[j++] });
  return out;
}

/** A change in one line, for a list: who did what, and how it was held. */
export function changeWords(c: ConfigChange): string {
  const what = c.action === "unset" ? "removed the value of" : c.action === "define" ? "defined" : c.action === "undefine" ? "removed the setting" : "set";
  const hold = c.status === "pending" ? " (waiting for approval)" : c.status === "rejected" ? " (rejected)" : c.status === "withdrawn" ? " (withdrawn)" : "";
  return `${c.actor} ${what} ${c.name}${c.retreat ? " as a retreat" : ""}${hold}`;
}

export type DriftState = "none" | "drifted" | "behind" | "failed" | "ok";

/** The badge of a place's delivery: drift is the most important thing to say, then a delivery that is behind or failed. */
export function driftState(d: Delivered | undefined): DriftState {
  if (!d) return "none";
  if (d.drifted) return "drifted";
  if (d.state === "failed") return "failed";
  if (d.behind) return "behind";
  return d.channel === "manual" ? "none" : "ok";
}

export const DRIFT_WORDS: Record<DriftState, string> = { none: "", drifted: "Drifted", behind: "Not delivered yet", failed: "Delivery failed", ok: "In sync" };

export const LANGUAGES = ["Go", "Java", "Node", "Python", ".NET"] as const;
export type Language = (typeof LANGUAGES)[number];

/** Minimal examples of the code that points an OpenFeature SDK at Launchway through OFREP, for a language: the provider packages are the OpenFeature project's and their options follow their releases, so these are a start to adapt, not a promise. The key is read from the environment. */
export function snippet(lang: Language, host: string, key: string, flag: string): string {
  const k = key || "YOUR_APPLICATION_KEY";
  switch (lang) {
    case "Go":
      return `import (
	"context"
	"os"

	"github.com/open-feature/go-sdk/openfeature"
	ofrep "github.com/open-feature/go-sdk-contrib/providers/ofrep"
)

provider := ofrep.NewProvider("${host}",
	ofrep.WithHeaderProvider(func() (string, string) { return "Authorization", "Bearer " + os.Getenv("LAUNCHWAY_KEY") }))
_ = openfeature.SetProviderAndWait(provider)
client := openfeature.NewClient("my-app")
on, _ := client.BooleanValue(context.Background(), "${flag}", false, openfeature.NewEvaluationContext("user-1", nil))
// LAUNCHWAY_KEY=${k}`;
    case "Java":
      return `import com.google.common.collect.ImmutableList;
import com.google.common.collect.ImmutableMap;
import dev.openfeature.contrib.providers.ofrep.OfrepProvider;
import dev.openfeature.contrib.providers.ofrep.OfrepProviderOptions;
import dev.openfeature.sdk.*;

OfrepProviderOptions options = OfrepProviderOptions.builder()
    .baseUrl("${host}")
    .headers(ImmutableMap.of("Authorization", ImmutableList.of("Bearer " + System.getenv("LAUNCHWAY_KEY"))))
    .build();
OpenFeatureAPI api = OpenFeatureAPI.getInstance();
api.setProviderAndWait(OfrepProvider.constructProvider(options));
Client client = api.getClient("my-app");
boolean on = client.getBooleanValue("${flag}", false, new ImmutableContext("user-1"));
// LAUNCHWAY_KEY=${k}`;
    case "Node":
      return `import { OpenFeature } from "@openfeature/server-sdk";
import { OFREPProvider } from "@openfeature/ofrep-provider";

await OpenFeature.setProviderAndWait(new OFREPProvider({
  baseUrl: "${host}",
  headers: [["Authorization", \`Bearer \${process.env.LAUNCHWAY_KEY}\`]],
}));
const client = OpenFeature.getClient("my-app");
const on = await client.getBooleanValue("${flag}", false, { targetingKey: "user-1" });
// LAUNCHWAY_KEY=${k}`;
    case "Python":
      return `from openfeature import api
from openfeature.contrib.provider.ofrep import OFREPProvider
from openfeature.evaluation_context import EvaluationContext
import os

api.set_provider(OFREPProvider(
    base_url="${host}",
    headers_factory=lambda: {"Authorization": "Bearer " + os.environ["LAUNCHWAY_KEY"]},
))
client = api.get_client("my-app")
on = client.get_boolean_value("${flag}", False, EvaluationContext(targeting_key="user-1"))
# LAUNCHWAY_KEY=${k}`;
    case ".NET":
      return `using OpenFeature;
using OpenFeature.Providers.Ofrep;

await Api.Instance.SetProviderAsync(new OfrepProvider(new OfrepOptions("${host}") {
    Headers = new() { ["Authorization"] = "Bearer " + Environment.GetEnvironmentVariable("LAUNCHWAY_KEY") }
}));
var client = Api.Instance.GetClient("my-app");
var on = await client.GetBooleanValueAsync("${flag}", false, EvaluationContext.Builder().SetTargetingKey("user-1").Build());
// LAUNCHWAY_KEY=${k}`;
  }
}

/** Live settings are flags named config.NAME. */
export const liveFlag = (name: string) => `config.${name}`;
