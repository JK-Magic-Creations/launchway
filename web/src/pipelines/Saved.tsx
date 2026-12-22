import { type ReactNode, useEffect, useRef } from "react";
import { Card } from "../kit/Card.tsx";
import { Link } from "../kit/Link.tsx";
import { viewAddress } from "../repositories/addresses.ts";
import { Name } from "../repositories/Name.tsx";
import type { Committed } from "./CommitForm.tsx";
import { shortCommit } from "./words.ts";

function Pull({ committed, repository, target }: Props) {
  const { pull_request: pull, branch } = committed.made;
  if (pull === undefined) {
    return null;
  }
  return pull.number === undefined ? (
    <p>{pull.problem}</p>
  ) : (
    <p>
      Pull request #{pull.number} into <Name>{target}</Name> is open:{" "}
      <Link to={viewAddress(repository, { tab: "compare", base: target, head: branch })}>see what it changes</Link>.
    </p>
  );
}

type Props = {
  readonly committed: Committed;
  readonly repository: string;
  readonly target: string;
};

/** Saved is what stands after a commit: the commit, the pull request, and, as its children, what became of a run. The focus moves
 * to it, as the button that was pressed is gone. */
export function Saved({ children, ...props }: Props & { readonly children: ReactNode }) {
  const { made } = props.committed;
  const here = useRef<HTMLDivElement>(null);
  useEffect(() => here.current?.focus(), []);
  return (
    <div ref={here} tabIndex={-1}>
      <Card title="Saved">
        <div role="status">
          <p>
            Committed{" "}
            <Link to={viewAddress(props.repository, { tab: "commits", ref: made.branch, commit: made.commit })}>
              {shortCommit(made.commit)}
            </Link>{" "}
            on <Name>{made.branch}</Name>.
            {made.base_moved ? " The branch had moved, and your commit went on top of what was there." : ""}
          </p>
          <Pull {...props} />
          {children}
        </div>
      </Card>
    </div>
  );
}
