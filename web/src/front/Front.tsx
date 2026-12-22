import type { ReactNode } from "react";
import { Cell, Grid, Split } from "../kit/layout.tsx";
import { Link } from "../kit/Link.tsx";
import "./front.css";

// The front page: what a visitor who is not signed in sees at "/". It reads nothing from the server. What it says works is held to
// docs/status.json: a part that is not built is said under "Coming next", never among the rest.

/** One step of the way a change goes, with an example of what it looks like. */
type Stop = { readonly title: string; readonly text: string; readonly example: ReactNode };

const stops: readonly Stop[] = [
  {
    title: "Your code lives here",
    text: "Private Git repositories over HTTPS and SSH. Push what you already have and its history comes with it. A new repository's default branch refuses force pushes and deletion, and you can add your own rules for branches and tags.",
    example: (
      <pre>
        <code>{`git remote add launchway <your repository>
git push launchway main`}</code>
      </pre>
    ),
  },
  {
    title: "A push starts your pipeline",
    text: "The pipeline is a file in your repository: each step is a container image and the commands to run in it. Start it with a push or by hand. Steps that do not wait for each other can run side by side.",
    example: (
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
    ),
  },
  {
    title: "Your machines do the work",
    text: "Put a Station on a laptop, a server or Kubernetes. It runs each step in a container or a pod. It calls out to Launchway, so you open nothing to the internet.",
    example: (
      <pre>
        <code>{`station join --server <this server> …
station run --executor container …`}</code>
      </pre>
    ),
  },
  {
    title: "You watch it happen",
    text: "Each step shows its state and its log while it runs. The files a step keeps are there to download afterwards.",
    example: (
      <ul>
        <li>test: succeeded</li>
        <li>build: running</li>
      </ul>
    ),
  },
  {
    title: "Your secrets stay with you",
    text: "The Station reads a secret on your side at the moment a step needs it, and hides its value in the step's log. You say which pipelines may use which secret.",
    example: (
      <pre>
        <code>{`secrets:
  TOKEN:
    store: deploy
    key: token`}</code>
      </pre>
    ),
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
    title: "No passwords",
    text: "You sign in with a passkey, so there is no password to guess or to steal.",
  },
];

const coming: readonly Point[] = [
  { title: "Pull requests and review", text: "Look over a change together and merge it here." },
  { title: "Test results and coverage", text: "See which tests a change broke, not a wall of text." },
  { title: "Security checks", text: "Catch leaked passwords, unsafe libraries and risky code before they ship." },
  { title: "Clearance", text: "A change waits for a yes from the right person. An AI agent can never give it." },
  {
    title: "Gradual rollout",
    text: "A few visitors get the new version first, and everyone goes back if errors rise.",
  },
  { title: "Run it on your laptop first", text: "Try the same pipeline before you push." },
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

function Points({ points }: { readonly points: readonly Point[] }) {
  return (
    <div className="front-points">
      <Grid>
        {points.map((p) => (
          <Cell key={p.title} span={6}>
            <div className="front-point">
              <h3>{p.title}</h3>
              <p>{p.text}</p>
            </div>
          </Cell>
        ))}
      </Grid>
    </div>
  );
}

export function Front() {
  return (
    <div className="front">
      <section className="front-hero" data-focal="" data-weight="focal">
        <h1 tabIndex={-1}>Your code’s runway to production.</h1>
        <p className="front-lead">
          Launchway keeps your Git repositories and runs your pipelines on your own machines. Every feature is included,
          for everyone.
        </p>
        <Ways />
      </section>
      <section aria-labelledby="front-how">
        <h2 id="front-how">How it works</h2>
        <ol className="runway">
          {stops.map((s) => (
            <li key={s.title}>
              <span className="lamp" aria-hidden="true" />
              <Split ratio="1:1">
                <div>
                  <h3>{s.title}</h3>
                  <p>{s.text}</p>
                </div>
                <figure>
                  <figcaption>Example</figcaption>
                  {s.example}
                </figure>
              </Split>
            </li>
          ))}
        </ol>
      </section>
      <section aria-labelledby="front-yours">
        <h2 id="front-yours">Built to be yours</h2>
        <Points points={yours} />
      </section>
      <section aria-labelledby="front-next" className="front-next">
        <h2 id="front-next">Coming next</h2>
        <p>None of these work yet. They are what we are building.</p>
        <ul className="runway unpaved">
          {coming.map((p) => (
            <li key={p.title}>
              <span className="lamp" aria-hidden="true" />
              <div>
                <h3>{p.title}</h3>
                <p>{p.text}</p>
              </div>
            </li>
          ))}
        </ul>
      </section>
      <section aria-labelledby="front-end" className="front-end">
        <h2 id="front-end">Bring your first change to the runway.</h2>
        <p>New Organizations are opened by invitation for now. Connect a machine and push.</p>
        <Ways />
      </section>
    </div>
  );
}
