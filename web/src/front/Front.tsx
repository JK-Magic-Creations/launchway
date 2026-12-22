import type { ReactNode } from "react";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { Cell, Grid, Split } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { ResultPill } from "../pipelines/parts.tsx";
import "./front.css";
import "../pipelines/pipelines.css";

// The front page: what a visitor who is not signed in sees at "/". It reads nothing from the server. What it says works is held to
// docs/status.json: a part that is not built is said under "Coming next", never among the rest.

/** One step of the way a change goes, with a picture of the product at that step, drawn with sample data. */
type Stop = { readonly title: string; readonly text: string; readonly name: string; readonly picture: ReactNode };

const code = (
  <>
    <p className="front-caption">checkout-api · main</p>
    <ul className="rows">
      <li className="row">
        <div className="row-line">
          <div className="row-main">
            <p className="row-title">Import: skip empty rows</p>
            <p className="row-meta">
              <code>3f9c2ab</code> · Sam Osei · 2 hours ago
            </p>
          </div>
        </div>
      </li>
      {[".launchway/", "cmd/", "internal/", "README.md"].map((file) => (
        <li key={file} className="row">
          <code>{file}</code>
        </li>
      ))}
    </ul>
  </>
);

const file = (
  <>
    <p className="front-caption">The pipeline file</p>
    <pre>
      <code>{`on:
  push: {}
steps:
  test:
    image: golang:1.26
    run: go test ./...
  build:
    image: golang:1.26
    needs: test
    run: make package`}</code>
    </pre>
  </>
);

const machine = (
  <ul className="rows">
    <li className="row">
      <div className="row-line">
        <Icon name="device" />
        <div className="row-main">
          <p className="row-title">
            <code>build-01</code>
          </p>
          <p className="row-meta">linux, kubernetes · last seen just now</p>
        </div>
        <Pill tone="ok">Active</Pill>
      </div>
    </li>
  </ul>
);

const run = (
  <>
    <p className="front-caption">checkout-build · run 42</p>
    <ul className="rows">
      <li className="row">
        <div className="row-line">
          <p className="row-main row-title">test</p>
          <span className="row-meta">1m 12s</span>
          <ResultPill status="passed" />
        </div>
      </li>
      <li className="row">
        <div className="row-line">
          <p className="row-main row-title">build</p>
          <ResultPill status="running" />
        </div>
      </li>
    </ul>
    <ol className="log-lines">
      <li>$ make package</li>
      <li>compiling checkout-api</li>
      <li>writing dist/checkout-api.tar</li>
    </ol>
  </>
);

const secret = (
  <>
    <p className="front-caption">checkout-build · deploy · log</p>
    <ol className="log-lines">
      <li>$ ./deploy.sh</li>
      <li>signing in with token ***</li>
      <li>uploaded checkout-api</li>
    </ol>
  </>
);

const stops: readonly Stop[] = [
  {
    title: "Your code lives here",
    text: "Private Git repositories over HTTPS and SSH. Push what you already have and its history comes with it. A new repository's default branch refuses force pushes and deletion, and you can add your own rules for branches and tags.",
    name: "A repository: its latest commit and its files",
    picture: code,
  },
  {
    title: "A push starts your pipeline",
    text: "The pipeline is a file in your repository: each step is a container image and the commands to run in it. Start it with a push or by hand. Steps that do not wait for each other can run side by side.",
    name: "A pipeline's file",
    picture: file,
  },
  {
    title: "Your machines do the work",
    text: "Put a Station on a laptop, a server or Kubernetes. It runs each step in a container or a pod. It calls out to Launchway, so you open nothing to the internet.",
    name: "A connected Station",
    picture: machine,
  },
  {
    title: "You watch it happen",
    text: "Each step shows its state and its log while it runs. The files a step keeps are there to download afterwards.",
    name: "A run: one step passed, one running, and its log",
    picture: run,
  },
  {
    title: "Your secrets stay with you",
    text: "The Station reads a secret on your side at the moment a step needs it, and hides its value in the step's log. You say which pipelines may use which secret.",
    name: "A step's log with the secret's value hidden",
    picture: secret,
  },
];

type Point = { readonly title: string; readonly text: string };

const yours: readonly Point[] = [
  {
    title: "Walls between Organizations",
    text: "Each Organization's data is kept apart inside the database itself.",
  },
  {
    title: "A record of every change",
    text: "What happened, who did it and when is written down with the change, and you can search it.",
  },
  {
    title: "Pages, command line, API and AI tools",
    text: "The command line and AI assistants use the same API, with the same permissions as a person, and an assistant is never given a decision to make.",
  },
  {
    title: "Sign in with a passkey",
    text: "Your fingerprint, your face or a security key opens the door.",
  },
];

const coming: readonly Point[] = [
  { title: "Pull requests and review", text: "Look over a change together." },
  { title: "Test results and coverage", text: "See which tests a change broke." },
  { title: "Security checks", text: "Catch leaked secrets and unsafe libraries." },
  { title: "Clearance", text: "A person says yes. An AI agent never can." },
  { title: "Gradual rollout", text: "A few visitors first, and back if errors rise." },
  { title: "Run it on your laptop first", text: "Try a pipeline before you push." },
];

function Ways() {
  return (
    <p className="front-ways">
      <Link to="/register" className="button primary">
        Register
      </Link>
      <Link to="/organization/sign-in" className="button secondary">
        Sign in
      </Link>
    </p>
  );
}

function Points({ points, className }: { readonly points: readonly Point[]; readonly className: string }) {
  return (
    <div className={className}>
      <Grid>
        {points.map((p) => (
          <Cell key={p.title} span={6}>
            <h3>{p.title}</h3>
            <p>{p.text}</p>
          </Cell>
        ))}
      </Grid>
    </div>
  );
}

export function Front() {
  return (
    <div className="front">
      <div className="front-run">
        <span className="front-tar" aria-hidden="true" />
        <section className="front-hero" data-focal="">
          <h1 tabIndex={-1}>Your code’s runway to production.</h1>
          <p className="front-lead">
            Launchway keeps your Git repositories and runs your pipelines on your own machines. Every feature is
            included, for everyone.
          </p>
          <Ways />
        </section>
        <section aria-labelledby="front-how">
          <h2 id="front-how" className="visually-hidden">
            How it works
          </h2>
          <ol className="front-stops">
            {stops.map((s) => (
              <li key={s.title}>
                <span className="front-lamp" aria-hidden="true" />
                <Split ratio="1:1">
                  <div>
                    <h3>{s.title}</h3>
                    <p>{s.text}</p>
                  </div>
                  <figure aria-label={s.name}>{s.picture}</figure>
                </Split>
              </li>
            ))}
          </ol>
          <p className="front-quiet">Pictures with sample data</p>
        </section>
      </div>
      <section aria-labelledby="front-yours" className="front-yours">
        <h2 id="front-yours">Built to be yours</h2>
        <Points points={yours} className="front-points" />
      </section>
      <section aria-labelledby="front-next">
        <h2 id="front-next">Coming next</h2>
        <p>None of these work yet. They are what we are building.</p>
        <Points points={coming} className="front-points front-coming" />
      </section>
      <section aria-labelledby="front-end" className="front-end">
        <h2 id="front-end">Bring your first change to the runway.</h2>
        <p>New Organizations are opened by invitation for now. Connect a machine and push.</p>
        <Ways />
      </section>
    </div>
  );
}
