// The brief of every routed page (WD-16): who it is for, the three questions it must answer in the first screen, its focal element and
// its one primary action (each a CSS selector, and the focal one real: the list, the form, the card the page is for), and what is
// deliberately left behind a click. A page without a brief fails the test in structure.test.tsx, and the browser gate measures
// where each page's focal element sits (pagecheck.ts).

export type Brief = {
  readonly audience: string;
  readonly questions: readonly [string, string, string];
  /** The one element the eye lands on first. */
  readonly focal: string;
  /** The page's one primary action, or null when it has none. */
  readonly primaryAction: string | null;
  /** What is left behind a click on purpose. */
  readonly belowTheFold: readonly string[];
  /** An "entrance" is a page that lets a person in (sign in, join, recover): one small form, centered on purpose. The browser gate does
   * not ask it to sit on a thirds line; it asks for everything else. */
  readonly kind: "page" | "entrance";
  /** The focal element is as long as its data (a list, a runway, a table): the browser gate asks for its top and its first 320 px on the
   * first screen, not the whole of it. A focal that is a card, a tile or a form is never tall. */
  readonly tall: boolean;
};

function brief(
  audience: string,
  questions: readonly [string, string, string],
  focal: string,
  primaryAction: string | null,
  belowTheFold: readonly string[],
): Brief {
  return { audience, questions, focal, primaryAction, belowTheFold, kind: "page", tall: false };
}

function entrance(
  audience: string,
  questions: readonly [string, string, string],
  belowTheFold: readonly string[],
): Brief {
  return { audience, questions, focal: leading, primaryAction: null, belowTheFold, kind: "entrance", tall: false };
}

const leading = "[data-focal]";

/** The brief of the front page, which a visitor gets at "/" in place of Home. */
export const frontBrief: Brief = brief(
  "A visitor who has not signed in.",
  ["What is this?", "What can it do today, and what is coming?", "How do I get in?"],
  leading,
  null,
  ["how it works", "what is coming"],
);

/** The brief of the trash, a view of the list of repositories that has no one thing to make. */
export const trashBrief: Brief = longer(
  brief(
    "Someone who moved a repository away, or removes it for good.",
    ["What is in the trash?", "Can I get it back?", "What goes for good?"],
    leading,
    null,
    ["a repository's code and history"],
  ),
);

/** longer marks a brief whose focal element is as long as its data. */
function longer(b: Brief): Brief {
  return { ...b, tall: true };
}
const primary = ".page-actions .button.primary";

export const briefs: Readonly<Record<string, Brief>> = {
  "/": brief(
    "A member of an Organization, and the operator before an Organization is open.",
    ["What needs me now?", "What did I run lately, and did it pass?", "Is the Organization healthy and set up?"],
    leading,
    null,
    ["every run", "the full list of repositories", "settings"],
  ),
  "/repositories": longer(
    brief(
      "Anyone who works in the Organization's code.",
      ["Which repositories are there?", "Which changed lately?", "How is each one's pipeline doing?"],
      leading,
      primary,
      ["a repository's files, branches and pull requests"],
    ),
  ),
  "/repositories/:repository": brief(
    "Someone about to change or review a repository.",
    ["Which branch am I looking at?", "What is in it?", "How do I get a copy?"],
    leading,
    null,
    ["the other branches and tags", "the history of commits", "a file's contents", "pull requests"],
  ),
  "/pipelines": longer(
    brief(
      "Anyone who ships from the Organization.",
      ["Which pipelines are failing?", "What ran last, and when?", "Which is mine?"],
      leading,
      primary,
      ["a pipeline's definition and its runs"],
    ),
  ),
  "/new-pipeline": longer(
    brief(
      "Someone adding a pipeline to a repository.",
      ["Which repository is it for?", "What will it do?", "How do I add it?"],
      leading,
      null,
      ["the two steps to finish", "the file text"],
    ),
  ),
  "/pipelines/:pipeline": longer(
    brief(
      "The person who writes or reviews a pipeline.",
      ["What does this pipeline do?", "What are its steps and in what order?", "How did its recent runs go?"],
      leading,
      primary,
      ["the file text", "older runs", "how to change the pipeline"],
    ),
  ),
  "/pipelines/:pipeline/runs/:number": longer(
    brief(
      "Someone reading a run.",
      ["Did it pass, and if not why?", "Which step stopped it?", "What did that step print?"],
      leading,
      null,
      ["earlier lines of a log", "the log of every other step", "the files of an artifact"],
    ),
  ),
  "/projects": longer(
    brief(
      "Owners and reviewers of what the Organization builds.",
      ["Which products and projects are there?", "How is each doing?", "Which need attention?"],
      leading,
      null,
      ["a project's components, security and graph"],
    ),
  ),
  "/projects/:project": brief(
    "The owner of a project.",
    ["Is it healthy?", "What is it made of?", "What are its open findings?"],
    leading,
    null,
    ["components in full", "the software graph", "relationships"],
  ),
  "/products/:product": longer(
    brief(
      "The owner of a product.",
      ["How are its projects doing together?", "How do they connect?", "What is its security picture?"],
      leading,
      null,
      ["each project's detail"],
    ),
  ),
  "/learn": brief(
    "Someone new to the Organization.",
    ["How far along am I?", "What is the next thing to do?", "How do I do it?"],
    leading,
    null,
    ["the lessons beyond the next one"],
  ),
  "/downloads": brief(
    "Someone installing the command line or a Station.",
    ["Which download is mine?", "What do I run to install it?", "How do I check it?"],
    leading,
    null,
    ["other platforms"],
  ),
  "/settings": brief(
    "A member or the operator looking for a setting.",
    ["What can I set up?", "Where is it?", "What is for the operator only?"],
    leading,
    null,
    ["each settings page"],
  ),
  "/account": brief(
    "A member managing their sign-in.",
    ["Which passkeys do I have?", "Where am I signed in?", "How do I get back in if I lose them?"],
    leading,
    null,
    ["account details", "recovery"],
  ),
  "/account/ssh-keys": longer(
    brief(
      "A member who pushes over SSH.",
      ["Which keys do I have?", "When was each used?", "How do I add one?"],
      leading,
      null,
      ["removing a key"],
    ),
  ),
  "/account/tokens": longer(
    brief(
      "A member who pushes over HTTPS or runs a program against the API.",
      ["How do I make one?", "Which do I have?", "When was each used, and when does it stop?"],
      leading,
      null,
      ["revoking a token"],
    ),
  ),
  "/deploy-keys": longer(
    brief(
      "An Owner who connects programs to repositories.",
      ["Which deploy keys exist and what do they reach?", "Which may write?", "How do I add one?"],
      leading,
      null,
      ["removing a key"],
    ),
  ),
  "/delegate": longer(
    brief(
      "A member who was sent here by the delegate command, to let a token decide for them.",
      ["Whose token is it?", "What may it decide, from where and for how long?", "What happens if it is tricked?"],
      leading,
      null,
      ["letting a token decide"],
    ),
  ),
  "/identity-providers": longer(
    brief(
      "An Owner who lets members sign in with their company account.",
      ["Which providers are connected, and on?", "How do I connect one?", "What happens when someone leaves?"],
      leading,
      null,
      ["replacing credentials", "removing a provider"],
    ),
  ),
  "/stations": longer(
    brief(
      "An Owner who connects machines to run pipeline work.",
      ["Which pools and Stations do I have?", "When was each seen?", "How do I connect one?"],
      leading,
      null,
      ["revoking a Station", "the join code and its commands"],
    ),
  ),
  "/installation": longer(
    brief(
      "The operator checking this installation.",
      ["Which server is this?", "What does it offer?", "Is it ready?"],
      leading,
      null,
      ["each operation"],
    ),
  ),
  "/api-explorer": longer(
    brief(
      "A developer who calls the API.",
      ["What operations are there?", "How do I call one?", "What does it answer?"],
      leading,
      null,
      ["each operation's page"],
    ),
  ),
  "/api-explorer/:operation": longer(
    brief(
      "A developer calling one operation.",
      ["What does this operation do?", "What does it take?", "What does it answer?"],
      leading,
      null,
      ["the schemas"],
    ),
  ),
  "/register": entrance(
    "A visitor who wants an Organization.",
    ["Can I register now?", "What do I do with an invitation?", "How do I sign in if I have a passkey?"],
    [],
  ),
  "/sign-in": entrance(
    "The operator.",
    ["How do I sign in?", "What if I lost my passkey?", "Is this the right server?"],
    ["recovery"],
  ),
  "/setup": entrance(
    "The operator setting up a new installation.",
    ["What do I need?", "Where does the host code go?", "What happens next?"],
    ["recovery"],
  ),
  "/organization/sign-in": entrance(
    "A member of an Organization.",
    ["Which Organization?", "How do I sign in?", "How do I join one?"],
    ["recovery"],
  ),
  "/sign-in/return/:organization/:connection": entrance(
    "A member who came back from an identity provider.",
    ["Did it work?", "What went wrong?", "How do I start again?"],
    ["nothing"],
  ),
  "/join": entrance(
    "Someone invited to an Organization.",
    ["Which Organization, and as what?", "How do I accept it?", "What if it expired?"],
    ["nothing"],
  ),
  "/recover": entrance(
    "Someone who lost every passkey.",
    ["What is a host code?", "Where do I paste it?", "What happens to my old passkeys?"],
    ["nothing"],
  ),
  "/operator/organizations": longer(
    brief(
      "The operator.",
      ["Which Organizations are there?", "Which are suspended?", "How do I make one?"],
      leading,
      null,
      ["an Organization's page"],
    ),
  ),
  "/operator/organizations/new": brief(
    "The operator making an Organization.",
    ["What do I name it?", "Who owns it?", "What happens next?"],
    leading,
    null,
    ["nothing"],
  ),
  "/operator/organizations/:id": brief(
    "The operator managing one Organization.",
    ["What state is it in?", "Who owns it?", "How do I suspend or delete it?"],
    leading,
    null,
    ["deletion"],
  ),
  "/operator/trail": longer(
    brief(
      "The operator auditing the installation.",
      ["What happened, in order?", "Who did it?", "How do I narrow it?"],
      leading,
      null,
      ["an entry's fields"],
    ),
  ),
  "/operator/account": brief(
    "The operator managing their sign-in.",
    ["Which passkeys do I have?", "Where am I signed in?", "How do I get back in?"],
    leading,
    null,
    ["recovery"],
  ),
  "/o/:slug/members": longer(
    brief(
      "An Owner or a member.",
      [
        "Who is a member, and who an Owner?",
        "How do I invite or remove someone?",
        "Who has not joined yet, and who left?",
      ],
      leading,
      null,
      ["a member's details"],
    ),
  ),
  "/o/:slug/trail": longer(
    brief(
      "An Owner auditing the Organization.",
      ["What happened, in order?", "Who did it?", "How do I narrow it?"],
      leading,
      null,
      ["an entry's fields"],
    ),
  ),
};
