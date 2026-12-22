import { useState } from "react";
import { exchange } from "../../api/http.ts";
import { type Reading, judgeForwarding } from "./forwarding.ts";

// An address of the range kept for documentation: no visitor has it.
const forged = "203.0.113.251";

async function readForged(): Promise<Reading> {
  const answer = await exchange("getInstallation", { headers: { "X-Forwarded-For": forged } });
  if (!answer.ok) {
    throw answer.problem;
  }
  return (JSON.parse(answer.text) as { request: Reading }).request;
}

/** ForwardingCheck sends a request with a forwarded address of its own making and says whether the server was taken in. */
export function ForwardingCheck({ client }: { readonly client: string }) {
  const [verdict, setVerdict] = useState("");
  const check = () => {
    setVerdict("Checking");
    readForged().then(
      (reading) => setVerdict(judgeForwarding(client, forged, reading)),
      () => setVerdict("The check could not be made. Try again."),
    );
  };
  return (
    <section>
      <p>
        Open this page through the public address, from outside your network, then check: the browser sends a forwarded
        address it made up, and the server must not believe it.
      </p>
      <button type="button" className="button" onClick={check}>
        Check the forwarded addresses
      </button>
      <p role="status">{verdict}</p>
      <details>
        <summary>Which proxies to name</summary>
        <p>
          Name one entry for each proxy a request passes that adds to X-Forwarded-For, the one that connects to the
          server first.
        </p>
        <p>A public proxy in front of a gateway that ends TLS: two entries.</p>
        <pre className="command">
          <code>{"-trusted-proxies <the gateway's networks> -trusted-proxies <the public proxy's networks>"}</code>
        </pre>
        <p>A public proxy in front of a gateway that passes TLS through to the edge proxy: one entry, for both.</p>
        <pre className="command">
          <code>{"-trusted-proxies <the edge proxy's networks>,<the gateway's networks>"}</code>
        </pre>
        <p>
          Do not name the public proxy there. A program a stranger runs on its platform has an address in its networks:
          the server would read past that address and believe whatever address the program wrote.
        </p>
      </details>
    </section>
  );
}
