import { useEffect, useRef, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import { useAction } from "../../app/useAction.ts";
import { Button } from "../../kit/Button.tsx";
import { Card } from "../../kit/Card.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { SelectField } from "../../kit/SelectField.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import { clusterCommands, lifetimes, machineCommands, minGit, parseLabels, parseUses } from "./commands.ts";

/** The code as the server gave it. It lives in this component's state only: never in the address, in storage, in a log or in an
 * error report, and gone when the panel is closed or left. */
type Issued = { readonly code: string | undefined; readonly expiresAt: string; readonly uses: number };

function Block({ title, text }: { readonly title: string; readonly text: string }) {
  return (
    <>
      <h4>{title}</h4>
      <pre className="command">
        <code>{text}</code>
      </pre>
    </>
  );
}

function Shown({
  issued,
  server,
  slug,
  onClose,
}: {
  readonly issued: Issued;
  readonly server: string;
  readonly slug: string;
  readonly onClose: () => void;
}) {
  const [copied, setCopied] = useState<"yes" | "no" | null>(null);
  const machine = machineCommands(server, slug);
  const cluster = clusterCommands(server, slug);
  const code = issued.code;
  const copy = () => {
    // A browser that gives the page no clipboard, as on an address that is not secure, is a copy that failed.
    Promise.resolve()
      .then(() => navigator.clipboard.writeText(code ?? ""))
      .then(
        () => setCopied("yes"),
        () => setCopied("no"),
      );
  };
  return (
    <Card title="Your join code" focal={true}>
      {code === undefined ? (
        <p>
          The code was issued, but this answer does not hold it: the server shows a code once and cannot show it again.
          Close this and issue a new one.
        </p>
      ) : (
        <>
          <p>
            <strong>This code is shown once.</strong> The server keeps only a check of it and cannot show it again, and
            it is forgotten here when you close this panel. Copy it now.
          </p>
          <p className="command">
            <code>{code}</code>
          </p>
          <div className="actions">
            <Button kind="primary" onClick={copy}>
              Copy the code
            </Button>
            <p className="muted" role="status">
              {copied === "yes"
                ? "Copied. Clear it from the clipboard once it is used."
                : copied === "no"
                  ? "Not copied: select the code and copy it."
                  : ""}
            </p>
          </div>
        </>
      )}
      <p>
        It lets {issued.uses === 1 ? "one Station" : `${issued.uses} Stations`} join, until{" "}
        <Time at={issued.expiresAt} />. Whoever holds it can join a Station of their own, so hand it only to the people
        who set up Stations.
      </p>
      {code === undefined ? null : (
        <>
          <h3>On a machine</h3>
          <p>
            The first command reads the code from standard input, so it is not in your shell history: run it, paste the
            code, press Enter, then Ctrl-D.
          </p>
          <p className="muted">Needs a running rootless Podman socket: systemctl --user enable --now podman.socket</p>
          <p className="muted">{`Needs git ${minGit} or newer, the oldest the Station runs against.`}</p>
          <Block title="1. Join the pool" text={machine.join} />
          <Block title="2. Run the Station" text={machine.run} />
          <h3>In Kubernetes</h3>
          <p>
            Keep the code in a Secret (paste it, press Enter, then Ctrl-D). Use the namespace of your release in place
            of <code>&lt;namespace&gt;</code>. Then set these values of the chart: everything in angle brackets is for
            you to fill in. The guide "Install on Kubernetes" says what each is.
          </p>
          <Block title="1. Keep the code" text={cluster.secret} />
          <Block title="2. Set the chart values" text={cluster.values} />
        </>
      )}
      <div className="actions">
        <Button onClick={onClose}>Close and forget the code</Button>
      </div>
    </Card>
  );
}

/** Connect issues a join code for one pool and shows it once, with the commands that use it. */
export function Connect({
  slug,
  pool,
  poolName,
  server,
}: {
  readonly slug: string;
  readonly pool: string;
  readonly poolName: string;
  readonly server: string;
}) {
  const [uses, setUses] = useState("1");
  const [life, setLife] = useState<string>("3600");
  const [labels, setLabels] = useState("");
  const [issued, setIssued] = useState<Issued | null>(null);
  const [checked, setChecked] = useState(false);
  const action = useAction();
  const opener = useRef<HTMLDivElement>(null);
  const closed = useRef(false);
  useEffect(() => {
    // Closing the panel takes its button away: the focus goes back to the button that opened it.
    if (issued === null && closed.current) {
      opener.current?.querySelector("button")?.focus();
    }
  }, [issued]);
  const usesRead = parseUses(uses);
  const labelsRead = parseLabels(labels);
  const issue = () => {
    setChecked(true);
    if ("error" in usesRead || "error" in labelsRead) {
      return;
    }
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "issueStationJoinCode",
        {
          path: { organization: slug, pool },
          headers: csrf,
          body: { uses: usesRead.uses, life_seconds: Number(life), labels: [...labelsRead.labels] },
        },
        signal,
      );
      setIssued({ code: data.code, expiresAt: data.expires_at, uses: data.uses });
    });
  };
  if (issued !== null) {
    return (
      <FocusHere label="Your join code">
        <Shown
          issued={issued}
          server={server}
          slug={slug}
          onClose={() => {
            closed.current = true;
            setIssued(null);
          }}
        />
      </FocusHere>
    );
  }
  return (
    <Card title={`Connect a Station to ${poolName}`}>
      <p className="muted">
        A join code lets a Station you run on your own machine join this pool. You get the code once, then the commands
        that use it.
      </p>
      <TextField
        label="How many Stations may use it"
        hint="Each Station that joins takes one use. One is the safest."
        value={uses}
        onChange={setUses}
        maxLength={4}
        {...(checked && "error" in usesRead ? { error: usesRead.error } : {})}
      />
      <SelectField
        label="How long it works"
        hint="After this it stops joining Stations, used or not."
        value={life}
        onChange={setLife}
        choices={lifetimes.map((l) => ({ value: l.value, label: l.label }))}
      />
      <TextField
        label="Labels (optional)"
        hint="Every Station that joins with the code gets them, for example linux x64. Separate them with spaces or commas."
        value={labels}
        onChange={setLabels}
        {...(checked && "error" in labelsRead ? { error: labelsRead.error } : {})}
      />
      <p className="hint">You may be asked for your passkey first.</p>
      <div className="actions" ref={opener}>
        <Button kind="primary" onClick={issue} busy={action.busy}>
          Issue a join code
        </Button>
      </div>
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} />
        </FocusHere>
      )}
    </Card>
  );
}
