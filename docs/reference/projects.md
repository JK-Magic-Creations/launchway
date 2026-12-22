---
title: "Projects reference"
level: reference
status: exists
question: "Which operations, settings, limits, errors and ledger entries do Projects define?"
---

# Projects reference

**Question.** Which operations, settings, limits, errors and ledger entries do Projects define?

**Up:** [Projects](../architecture/projects/index.md) · [Reference](index.md)

Tables for `kernel/projects`. The reasons are in [Projects](../architecture/projects/index.md).

## Operations

Every operation is an Organization operation under `/v1/organizations/{organization}`, in the contract fragment `kernel/projects/contract.yaml`.

| Operation | Method and path | Permission | Notes |
|---|---|---|---|
| `listProjects` | `GET /projects` | `project.read` | One folder in path order (`parent`, or the top when left out), or every Project whose path starts with `prefix`; not both. A page of at most 200. |
| `createProject` | `POST /projects` | `project.create` | Body `name` and, to make it below another, `parent`. Answers `201` with `ETag` and `Location`. `Idempotency-Key` optional. |
| `getProject` | `GET /projects/{project}` | `project.read` | Answers with `ETag`. |
| `updateProject` | `PATCH /projects/{project}` | `project.manage` | Any of `name`, `parent` (a Project) or `top: true`, and `archived`. Requires `If-Match`. A restore is made first, then the move, then an archive. |
| `deleteProject` | `DELETE /projects/{project}` | `project.delete` | `recursive=true` deletes the empty Projects below as well. Requires `If-Match`. |
| `resolveProjectPath` | `GET /project-path?path=` | `project.read` | The Project at a path, or the one an old path leads to. |
| `listProjectResources` | `GET /projects/{project}/resources` | `project.read` | What the Project holds (a kind only for a caller who holds the permission to read it, such as `git.read`, who sees what the kind's own list shows them, private ones included and ones in the trash not; per-resource grants will refine this), of every module or of one `kind`, in the order of kind and id, with the name each module gave it in the software graph. A page of at most 200. |
| `moveProjectResource` | `POST /projects/{project}/resources/{resource}/move` | `project.manage` | Body `to`, a Project. Moves a resource of any module out of the Project the route names. Neither Project may be archived; to the Project it is in changes nothing. What follows the resource, such as the pipelines of a repository, goes with it. `Idempotency-Key` optional. |
| `moveProjectResources` | `POST /projects/{project}/resources/move` | `project.manage` | Body `resources` (at most 200 ids) and `to`. Moves all of them or none. `Idempotency-Key` optional. |
| `getProjectSettings` | `GET /project-settings` | `project.read` | The Organization's depth, the installation's ceiling and whether public resources are allowed. |
| `updateProjectSettings` | `PUT /project-settings` | `project_settings.manage` | Requires `If-Match`. |

The permissions are granted by default to: `project.read` to every role; `project.create`, `project.manage` and `project.delete` to Maintainer and Owner; `project_settings.manage` to Owner.

## Problem codes

| Code | Status | Meaning |
|---|---|---|
| `project_not_empty` | 409 | The Project holds a resource, or a child and the deletion is not recursive. |
| `project_archived` | 409 | The Project or one above it is archived; it can be read and not changed. |
| `default_project` | 409 | The default Project is not deleted, archived or moved below another. |
| `project_limit` | 409 | The Organization has its limit of Projects, or a move or deletion is larger than the subtree limit. |
| `already_exists` | 409 | Another Project has the path. |
| `unprocessable` | 422 | A name outside the grammar, a depth past the Organization's, a move below itself, a setting outside the installation's, or `parent` with `prefix`. |
| `not_found` | 404 | No such Project in the Organization, also for a Project of another Organization. |

## Settings

The Organization's own settings, changed by `updateProjectSettings`. No row means the defaults.

| Setting | Default | Range |
|---|---|---|
| `max_depth` | the installation's `-project-depth` (8) | 1 to the installation's ceiling |
| `allow_public` | false | true or false |

## Limits

Each limit is a field of `projects.Config`, set by a server flag ([Configuration](configuration.md#server-flags)); zero takes the default.

| Limit | Default | Field | Flag |
|---|---|---|---|
| Deepest an Organization may set | 16 (never above 64, `HardDepth`) | `DepthCeiling` | `-project-depth-ceiling` |
| Depth of an Organization that set none | 8 | `Depth` | `-project-depth` |
| Projects of one Organization | 10,000 | `ProjectLimit` | `-project-limit` |
| Old paths kept by one Organization | 10,000 | `AliasLimit` | `-project-alias-limit` |
| Projects one move rewrites or one recursive deletion removes | 1,000 | `SubtreeLimit` | `-project-subtree-limit` |
| Items of one page read by a module | 1,000 | `PageLimit` | none |
| Length of a name | 63 bytes | `nameGrammar` | none |
| Length of a path | 4,096 bytes | `maxPathBytes` | none |

## Go error values

| Error | Meaning |
|---|---|
| `ErrNotFound` | No such Project or resource in the Organization, or a resource of another module. |
| `ErrTaken` | The path, or the resource id, is in use. |
| `ErrName` | A name or path outside the grammar. |
| `ErrDepth` | Deeper than the Organization allows. |
| `ErrLimit` | Past the Organization's number of Projects or the subtree limit. |
| `ErrCycle` | A Project moved below itself. |
| `ErrNotEmpty` | A deletion of a Project that holds something. |
| `ErrDefault` | A deletion, archive or move below another of the default Project. |
| `ErrArchived` | A change of something frozen. |
| `ErrVersion` | A change from a version that is no longer current. |
| `ErrKind` | A kind of resource the module did not declare. |
| `ErrVisibility` | A visibility that is not one of the three, or public while the Organization does not allow it. |
| `ErrSetting` | A setting outside what the installation allows. |
| `ErrConfig` | `projects.New` was given a configuration it cannot run with. |

## Ledger entries

Every entry's thing is the Project (or the resource, or the Organization for a setting). The facts are those of `fields` in `kernel/projects/kinds.go`.

| Kind | When |
|---|---|
| `projects.project.created` | A Project was made; the default Project's entry has `is_default`. |
| `projects.project.renamed` | A Project was given another name. |
| `projects.project.moved` | A Project was moved, with its subtree. |
| `projects.project.archived` | A Project was archived. |
| `projects.project.restored` | An archived Project was made active again. |
| `projects.project.deleted` | A Project was deleted; a recursive deletion writes one for each, with `is_recursive` and `root_id`. |
| `projects.settings.changed` | The Organization changed its depth or whether public resources are allowed. |
| `projects.settings.public_carried` | The upgrade allowed public resources for an Organization that had public repositories already. |
| `projects.resource.placed` | A module placed a resource. |
| `projects.resource.moved` | A resource was moved to another Project. |
| `projects.resource.removed` | A module removed a resource. |
| `projects.resource.visibility_changed` | A resource's visibility was changed. |
| `projects.hooks.caught_up` | A module whose hooks were new was told of a page of the Projects that were there before them, or of the Projects made while it was being told (`module`, `projects`); one for each page. |
| `projects.graph.backfilled` | A page of the Projects that were there before the software graph, or changed while an older build served, was written into it, or the nodes of Projects deleted meanwhile were ended (`projects`, `removed`); one for each page. |

## Where repositories and pipelines live

Every repository and every pipeline is a resource of one Project. One made with no `project` is in the default Project, which is where nothing has a Project yet. Naming another Project when making one takes `project.place`, besides the permission to make it. A pipeline is made beside its repository and goes where that is moved; a person who moves the pipeline elsewhere stops that, and moving it back starts it again. What an earlier build made is given its place in the default Project by a job the server queues for each Organization after a change of build.

A public repository is read with no sign-in only while the Organization allows public resources (`allow_public`), on every way in; while it does not, making a repository public is refused and a public one is read as internal. An Organization that had public repositories before this setting held them has it turned on once, by the upgrade, and the ledger says so (`projects.settings.public_carried`, with how many). Until the job has placed a repository, its own visibility decides, so nothing goes dark and nothing opens while servers of two builds serve.
