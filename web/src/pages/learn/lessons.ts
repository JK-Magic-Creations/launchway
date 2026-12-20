// The lessons of Learn: static content shipped with the application. Each is short, plain and has one task. What is done is judged
// elsewhere, from what the server holds (progress.ts); a lesson says nothing about the person's own Organization.
export type Lesson = {
  readonly id: "repository" | "ssh" | "push" | "pipeline" | "run" | "deploy-key" | "member" | "station";
  readonly title: string;
  readonly text: string;
  /** The one thing to do, and where. */
  readonly task: string;
  readonly to: string | null;
};

export const lessons: readonly Lesson[] = [
  {
    id: "repository",
    title: "Create a repository",
    text: "A repository holds your code and its history. Everything else here starts from one: pipelines are files in it, and runs are of it.",
    task: "Make an empty repository, or push one you already have.",
    to: "/repositories",
  },
  {
    id: "ssh",
    title: "Add an SSH key",
    text: "An SSH key lets your computer push and pull without a password. The server keeps the public half; the private half never leaves your computer.",
    task: "Paste the contents of your .pub file. You are asked for your passkey first.",
    to: "/account/ssh-keys",
  },
  {
    id: "push",
    title: "Push your code",
    text: "Pushing sends your commits to the repository. The clone address is on the repository's page: use the SSH one once your key is added.",
    task: "Run git push to your repository, from a clone or with the address added as a remote.",
    to: "/repositories",
  },
  {
    id: "pipeline",
    title: "Add a pipeline file",
    text: "A pipeline is a file in your repository, named launchway.yml. The file wins: the page shows it as a runway and changes it in place, but the file is the truth.",
    task: "Commit a launchway.yml with one step that runs your tests.",
    to: "/pipelines",
  },
  {
    id: "run",
    title: "Read a run",
    text: "Every push starts a run. A run shows each step's result, and when one fails it says which, and why the later ones were skipped.",
    task: "Open the latest run and find its first failed step, or confirm that all passed.",
    to: "/pipelines",
  },
  {
    id: "deploy-key",
    title: "Add a deploy key",
    text: "A deploy key is a key for a program, not a person. It clones only the repositories you name, and it is read only unless you allow writing.",
    task: "Add a key for one tool and name the one repository it needs.",
    to: "/deploy-keys",
  },
  {
    id: "member",
    title: "Invite a teammate",
    text: "Members share the Organization. An Owner gives the roles, and the last Owner always keeps theirs.",
    task: "Ask the operator to send an invitation, then see your teammate in Members.",
    to: null,
  },
  {
    id: "station",
    title: "Connect a Station",
    text: "A Station is a machine that runs your pipelines. Install it where the work should happen and join it to a pool with a one-time code.",
    task: "Install a Station from Downloads, then join it to a pool.",
    to: null,
  },
];
