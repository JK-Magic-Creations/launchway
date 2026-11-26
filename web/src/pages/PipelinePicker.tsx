import { useCallback } from "react";
import { useLoad } from "../guided/useLoad";
import { pipelineList, type PipelineInfo } from "../pipelineFiles";
import { onLink } from "../router";

/** The links across a repository's pipeline files. Nothing is drawn for one file: there is nothing to pick. */
export function PipelineChoices({ list, current, hrefFor, name }: { list: PipelineInfo[]; current: string; hrefFor: (key: string) => string; name: string }) {
  if (list.length < 2) return null;
  return (
    <nav className="pnav" aria-label={`Pipeline files of ${name}`}>
      {list.map((f) => (
        <a key={f.key} href={hrefFor(f.key)} onClick={onLink} aria-current={f.key === current ? "page" : undefined}
          title={f.problem ? `${f.path}: ${f.problem}` : f.path}>
          {f.key || "default"}{f.problem ? " (has a problem)" : ""}
        </a>
      ))}
    </nav>
  );
}

/** PipelinePicker lists the repository's pipeline files at a branch and links to each. */
export function PipelinePicker({ name, branch, current, hrefFor }: { name: string; branch: string; current: string; hrefFor: (key: string) => string }) {
  const fn = useCallback(() => pipelineList(name, branch), [name, branch]);
  const list = useLoad(fn).data;
  return list ? <PipelineChoices list={list} current={current} hrefFor={hrefFor} name={name} /> : null;
}
