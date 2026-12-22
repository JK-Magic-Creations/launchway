import { useCallback, useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import { Notice } from "../kit/Notice.tsx";
import { Failed } from "./Failed.tsx";
import { Archive, General, OldName, ToTrash, VisibilityCard } from "./General.tsx";
import { DeployKeys, Mirrors } from "./Reach.tsx";
import { RefRules } from "./RefRules.tsx";
import { readVersion } from "./version.ts";

type Props = {
  readonly slug: string;
  readonly name: string;
  /** The repository as it was just read, for the page around the settings. */
  readonly onRead: (repository: Schemas["GitRepository"]) => void;
};

function Read({
  slug,
  name,
  onRead,
  round,
  onDone,
}: Props & { readonly round: number; readonly onDone: (words: string) => void }) {
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) => {
        const version = await readVersion(slug, name, signal);
        onRead(version.repository);
        return { ...version, round };
      },
      [slug, name, onRead, round],
    ),
  );
  if (read.state === "loading") {
    return <Loading what="the settings" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The settings" />;
  }
  const { repository, etag } = read.value;
  // Each card starts again from what was read after a change.
  const change = { slug, repository, etag, onChanged: onDone };
  return (
    <Stack key={etag}>
      <General {...change} />
      <VisibilityCard {...change} />
      <RefRules slug={slug} repository={repository.name} round={round} onDone={onDone} />
      <DeployKeys slug={slug} id={repository.id} />
      <Mirrors slug={slug} repository={repository.name} round={round} onDone={onDone} />
      <OldName {...change} />
      <Archive {...change} />
      <ToTrash {...change} />
    </Stack>
  );
}

/** Settings changes a repository: its name, default branch, who may read it, what protects its branches, and where it is copied;
 * and it moves it to the trash. */
export function Settings(props: Props) {
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const done = (words: string) => {
    setNotice(words);
    setRound((r) => r + 1);
  };
  return (
    <Stack>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      <Read {...props} round={round} onDone={done} />
    </Stack>
  );
}
