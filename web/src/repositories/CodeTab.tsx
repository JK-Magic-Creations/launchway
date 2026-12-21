import { BranchBar } from "../kit/BranchBar.tsx";
import { Card } from "../kit/Card.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Split, Stack } from "../kit/layout.tsx";
import { Link } from "../kit/Link.tsx";
import { Pill } from "../kit/Pill.tsx";
import { RowList } from "../kit/RowList.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { Time } from "../kit/Time.tsx";
import { projectAddress } from "../projects/addresses.ts";
import { repositoryAddress } from "./addresses.ts";
import type { Branch, Repository } from "./model.ts";

function Files({ repo, branch }: { readonly repo: Repository; readonly branch: Branch }) {
  return (
    <section className="card files" aria-label={`Files on ${branch.name}`}>
      <p className="file-head">
        <strong>{branch.commit.author}</strong> {branch.commit.subject}
        <span className="file-sha">
          <code>{branch.commit.sha}</code> · <Time at={branch.commit.at} relative={true} />
        </span>
      </p>
      <RowList
        label={`Files on ${branch.name}`}
        rows={repo.files.map((f) => ({
          id: f.name,
          icon: { name: f.kind === "folder" ? "folder" : "code", tone: "neutral" },
          title: f.name,
          detail: f.subject,
          end: f.when,
        }))}
      />
      <div className="readme">
        <h2>{repo.readme.title}</h2>
        <p>{repo.readme.text}</p>
        <p>
          <code>{repo.readme.commands}</code>
        </p>
      </div>
    </section>
  );
}

function Side({ repo, branch }: { readonly repo: Repository; readonly branch: Branch }) {
  const fromProject = repo.gates.filter((g) => g.from === "project").length;
  return (
    <Stack>
      <Card title="Pipelines in this repository">
        <RowList
          label="Pipelines"
          rows={repo.pipelines.map((p) => ({
            id: p.name,
            title: p.name,
            detail: `${p.file} · ${p.trigger}`,
            code: true,
            end: (
              <>
                <Pill tone={p.latest.tone}>{p.latest.words}</Pill>
                <span className="branch-line">{p.run}</span>
              </>
            ),
          }))}
        />
      </Card>
      <Card title="Quality gates">
        <RowList
          label="Quality gates"
          rows={repo.gates.map((g) => ({
            id: g.id,
            title: g.title,
            detail: g.detail,
            end: <Pill tone={g.met ? "ok" : "bad"}>{g.met ? "Met" : "Not met"}</Pill>,
          }))}
        />
        <p className="branch-line">
          {fromProject} come from the project {repo.project?.name ?? ""} · {repo.gates.length - fromProject} are this
          repository's own
        </p>
      </Card>
      <Card title="Security by branch">
        <RowList
          label="Security by branch"
          rows={repo.branches
            .filter((b) => b.view.security !== null)
            .slice(0, 4)
            .map((b) => ({
              id: b.name,
              title: <code>{b.name}</code>,
              detail: b.securityChange?.words ?? "Baseline",
              end: (
                <>
                  {b.view.security?.pills.map((p) => (
                    <Pill key={p.words} tone={p.tone}>
                      {p.words}
                    </Pill>
                  ))}
                </>
              ),
              to: repositoryAddress(repo.name, "code", b.name),
            }))}
        />
      </Card>
      <Card title="About">
        <Facts
          items={[
            {
              name: "Project",
              value:
                repo.project === null ? "None" : <Link to={projectAddress(repo.project.id)}>{repo.project.name}</Link>,
            },
            { name: "Owner", value: repo.owner },
            {
              name: "Mirror",
              value:
                repo.mirror === null ? (
                  "None"
                ) : (
                  <>
                    to {repo.mirror.to} <Pill tone={repo.mirror.state.tone}>{repo.mirror.state.words}</Pill>
                  </>
                ),
            },
            { name: "Size", value: repo.size },
            { name: "Viewing", value: branch.name },
          ]}
        />
        <p className="branch-line">{repo.languages.map((l) => `${l.name} ${l.percent}%`).join(" · ")}</p>
      </Card>
    </Stack>
  );
}

/** CodeTab is the branch bar over the files and what sits beside them. Everything on it follows the branch picked. */
export function CodeTab({
  repo,
  branch,
  onBranch,
}: {
  readonly repo: Repository;
  readonly branch: Branch;
  readonly onBranch: (name: string) => void;
}) {
  return (
    <Stack>
      <div className="bar-pick">
        <SelectField
          label="Branch"
          value={branch.name}
          onChange={onBranch}
          choices={repo.branches.map((b) => ({ value: b.name, label: b.isDefault ? `${b.name} (default)` : b.name }))}
        />
        <p className="branch-line">
          <Icon name="graph" />{" "}
          {branch.isDefault
            ? "The default branch: other branches are compared with it."
            : `${branch.behind} behind · ${branch.ahead} ahead of main`}
        </p>
      </div>
      <BranchBar view={branch.view} as="bar" />
      <Split ratio="2:1">
        <Files repo={repo} branch={branch} />
        <Side repo={repo} branch={branch} />
      </Split>
    </Stack>
  );
}
