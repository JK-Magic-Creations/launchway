import { useCallback } from "react";
import type { Schemas } from "../../api/contract.gen.ts";
import { useRead } from "../../app/useRead.ts";
import { Pill } from "../../kit/Pill.tsx";
import { RowList } from "../../kit/RowList.tsx";
import { Time } from "../../kit/Time.tsx";
import { viewAddress } from "../../repositories/addresses.ts";
import { Name } from "../../repositories/Name.tsx";
import { type Listed, readLastCommit } from "./data.ts";

type Repository = Schemas["GitRepository"];

const visibility = { private: "Private", internal: "Internal", public: "Public" } as const;

/** useLastCommits reads the newest commit of each repository shown, one request each. A repository whose commits cannot be read, or
 * that has none, says its default branch instead. */
function useLastCommits(slug: string, names: string): ReadonlyMap<string, Listed | null> {
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) =>
        new Map(
          await Promise.all(
            (names === "" ? [] : names.split("/")).map(
              async (name) => [name, await readLastCommit(slug, name, signal).catch(() => null)] as const,
            ),
          ),
        ),
      [slug, names],
    ),
  );
  return read.state === "done" ? read.value : new Map();
}

/** ChangedList is the repositories changed most recently, each with what was done last and by whom. */
export function ChangedList({
  slug,
  repositories,
}: {
  readonly slug: string;
  readonly repositories: readonly Repository[];
}) {
  // A repository's name holds no slash, so it can join the names of those to read.
  const commits = useLastCommits(slug, repositories.map((r) => r.name).join("/"));
  return (
    <RowList
      label="The repositories changed most recently"
      rows={repositories.map((r) => {
        const commit = commits.get(r.name) ?? null;
        return {
          id: r.id,
          icon: { name: "repository", tone: "neutral" },
          title: (
            <>
              <Name>{r.name}</Name> <Pill>{visibility[r.visibility]}</Pill>
            </>
          ),
          detail:
            commit === null ? (
              <>
                Default branch <Name>{r.default_branch}</Name>
                {r.archived ? ", archived" : ""}
              </>
            ) : (
              <>
                “<Name>{commit.subject}</Name>” by <Name>{commit.author}</Name>
              </>
            ),
          end: <Time at={commit === null ? r.updated_at : commit.committed_at} relative={true} />,
          to: viewAddress(r.name),
        };
      })}
    />
  );
}
