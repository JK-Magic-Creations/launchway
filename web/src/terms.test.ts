import { afterEach, describe, expect, it } from "vitest";
import { makeTerms, renameableKeys, resetTerms, setTerms, termProblem, terms, vocabulary } from "./terms";

describe("the terms module", () => {
  afterEach(() => resetTerms());

  it("shows the plain words, with the ruling's level names", () => {
    const t = makeTerms();
    expect([t.label("installation"), t.label("organization"), t.label("unit"), t.label("project")]).toEqual(["Organization", "Group", "Project", "Repository"]);
    expect(t.plural("project")).toBe("Repositories");
    expect(t.label("guide")).toBe("Assistant");
    expect([t.label("clearance"), t.label("go"), t.label("no_go"), t.label("hold")]).toEqual(["Clearance", "Approve", "Reject", "Freeze"]);
    expect([t.label("flight_plan"), t.label("maneuver"), t.label("hangar"), t.label("logbook"), t.label("preflight"), t.label("payload")]).toEqual(["Pipeline template", "Step template", "Library", "Audit log", "Checks", "Contents"]);
    expect(t.label("site_agent")).toBe("Site agent");
  });

  it("ignores a set an older installation chose: there is one set of words", () => {
    expect(makeTerms({ set: "business" }).label("unit")).toBe("Project");
    expect(makeTerms({ set: "pirate" }).label("guide")).toBe("Assistant");
  });

  it("uses American spelling", () => {
    for (const w of vocabulary()) expect(JSON.stringify([w.word, w.plain])).not.toMatch(/isation|organis/i);
  });

  it("has a plain meaning and a capitalized name for every word, and only three theme words", () => {
    expect(vocabulary().length).toBeGreaterThan(50);
    for (const w of vocabulary()) {
      expect(w.meaning, w.key).not.toBe("");
      expect(w.word.one[0], w.key).toMatch(/[A-Z]/);
      expect(w.plain.one[0], w.key).toMatch(/[A-Z]/);
    }
    expect(vocabulary().filter((w) => w.word.one !== w.plain.one).map((w) => w.key).sort()).toEqual(["clearance", "deploy", "run"]);
    expect(renameableKeys()).not.toContain("running");
  });

  it("gives the ruling's words", () => {
    const a = makeTerms();
    const pairs: [string, string, string][] = [["runner", "Runner", "Runner"], ["runner_group", "Runner pool", "Runner pool"], ["run", "Flight", "Run"], ["queue", "Queue", "Queue"], ["run_log", "Logs", "Logs"],
      ["debrief", "Test report", "Test report"], ["schedule", "Schedule", "Schedule"], ["deploy", "Launch", "Deploy"], ["environment", "Environment", "Environment"],
      ["rollback", "Rollback", "Rollback"], ["emergency_rollback", "Emergency rollback", "Emergency rollback"], ["canary", "Canary", "Canary"], ["post_deploy_watch", "Post-launch watch", "Post-launch watch"],
      ["toggle", "Feature toggle", "Feature toggle"], ["kill_switch", "Kill switch", "Kill switch"], ["release_unit", "Release group", "Release group"], ["home", "Home", "Home"],
      ["monitoring", "Monitoring", "Monitoring"], ["notifications", "Notifications", "Notifications"], ["registry", "Artifacts", "Artifacts"], ["artifact", "Artifact", "Artifact"],
      ["standards", "Policies", "Policies"], ["scan", "Security scan", "Security scan"], ["dependency_updates", "Dependency updates", "Dependency updates"], ["chaos_test", "Chaos test", "Chaos test"],
      ["learn", "Learn", "Learn"], ["owner", "Owner", "Owner"], ["approver", "Approver", "Approver"], ["developer", "Developer", "Developer"], ["viewer", "Viewer", "Viewer"],
      ["queued", "Queued", "Queued"], ["running", "Running", "Running"], ["succeeded", "Succeeded", "Succeeded"], ["canceled", "Canceled", "Canceled"], ["rolled_back", "Rolled back", "Rolled back"],
      ["clearance", "Clearance", "Approval"]];
    for (const [k, word, plain] of pairs) { expect(a.word(k), k).toBe(word); expect(a.plain(k), k).toBe(plain); expect(a.themed(k), k).toBe(word !== plain); }
    expect(a.plural("run")).toBe("Flights");
    expect(a.plural("registry")).toBe("Artifacts");
  });

  it("has verb forms and button words", () => {
    const a = makeTerms();
    expect([a.verb("deploy"), a.verb("deploy", "did"), a.verb("deploy", "doing")]).toEqual(["launch", "launched", "launching"]);
    expect([a.verb("rollback"), a.verb("rollback", "did"), a.verb("rollback", "doing")]).toEqual(["roll back", "rolled back", "rolling back"]);
    expect(a.action("deploy")).toBe("Launch");
    expect(a.action("rollback")).toBe("Roll back");
    expect(a.action("emergency_rollback")).toBe("Roll back immediately");
    // A rename replaces the verb too: the installation's word is used as written.
    expect(makeTerms({ overrides: { deploy: "Ship" } }).verb("deploy", "did")).toBe("ship");
  });

  it("is capitalized as a name in the middle of a sentence for levels and theme words, and plain English for the rest", () => {
    expect(makeTerms().lower("run")).toBe("Flight");
    expect(makeTerms().lower("project")).toBe("Repository");
    expect(makeTerms().lower("runner")).toBe("runner");
    expect(makeTerms().lower("unit")).toBe("Project");
    expect(makeTerms().say("each {run} on a {runner}; {Runs}; {deploy:doing}; {run:plain}")).toBe("each Flight on a runner; Flights; launching; run");
  });

  it("renames a single term, and the rest keep the set's word", () => {
    const t = makeTerms({ overrides: { guide: "Co-pilot", unit: "Crew" } });
    expect(t.label("guide")).toBe("Co-pilot");
    expect(t.label("unit")).toBe("Crew");
    expect(t.plural("unit")).toBe("Crews");
    expect(t.label("organization")).toBe("Group");
  });

  it("takes a plural of its own and forms regular plurals", () => {
    expect(makeTerms({ overrides: { organization: "Company" } }).plural("organization")).toBe("Companies");
    expect(makeTerms({ overrides: { unit: "Crew", unit_plural: "Crews!" } }).plural("unit")).toBe("Crews!");
    expect(makeTerms({}).plural("installation")).toBe("Organizations");
  });

  it("gives a readable fallback for a key it does not know", () => {
    const t = makeTerms();
    expect(t.label("some_new_thing")).toBe("Some new thing");
    expect(t.lower("some_new_thing")).toBe("some new thing");
    expect(t.say("keep {nothing_known} here")).toBe("keep {nothing_known} here");
  });

  it("fills a sentence: {clearance}, {Clearance} and {clearances}", () => {
    const t = makeTerms();
    expect(t.say("Waiting for {clearance}. {Hold} windows. All {clearances}.")).toBe("Waiting for Clearance. Freeze windows. All Clearances.");
    expect(t.say("a {hold} window and the {logbook}")).toBe("a freeze window and the audit log");
  });

  it("keeps a capital inside a renamed word (a name or an acronym) in the middle of a sentence", () => {
    expect(makeTerms({ overrides: { guide: "AskOps" } }).say("the {guide}")).toBe("the AskOps");
  });

  it("counts a level name an older installation set, below a rename", () => {
    const t = makeTerms({ levels: { unit: { singular: "Crew", plural: "Crews" } }, overrides: { project: "Service" } });
    expect(t.label("unit")).toBe("Crew");
    expect(t.label("project")).toBe("Service");
    // The server's own built-in names are not an override: the table's word shows through.
    expect(makeTerms({ levels: { unit: { singular: "Unit", plural: "Units" }, organisation: { singular: "Organisation", plural: "Organisations" } } }).label("unit")).toBe("Project");
  });

  it("is global once set, and says so to whoever listens", () => {
    setTerms({ overrides: { go: "Yes" } });
    expect(terms().label("go")).toBe("Yes");
    resetTerms();
    expect(terms().label("go")).toBe("Approve");
  });

  it("refuses a label the server would refuse", () => {
    expect(termProblem("Crew")).toBeNull();
    expect(termProblem("")).not.toBeNull();
    expect(termProblem("<b>x</b>")).not.toBeNull();
    expect(termProblem("x".repeat(41))).not.toBeNull();
  });
});
