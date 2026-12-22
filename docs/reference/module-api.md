---
title: "Module API"
level: reference
status: exists
question: "Which identifiers do the module and unit-of-work packages export?"
---

# Module API

**Question.** Which identifiers do the module and unit-of-work packages export?

**Up:** [Modules](../architecture/modules/index.md)

The tables list the exported identifiers of `kernel/module` (in `kernel/module/manifest.go`, `load.go`, `kit.go`, `migrations.go`) and `kernel/work` (in `kernel/work/*.go`), sorted by name.

## kernel/module

| Identifier | Kind | Meaning |
|---|---|---|
| `Blobs` | struct | The module's way to the bytes of its work, which `Kit.Blobs` returns: `Written`, `Discard`, `Read`, `Release` |
| `Deps` | struct | What the kernel gives `Set.Start`: `Jobs`, `Queue`, `Clock`, `Logger`, `StartBudget`, `Blobs` |
| `ErrManifest` | error | A manifest, or the set, that `Load` refuses |
| `ErrStart` | error | A module that did not start, or bound what it did not declare |
| `JobKind` | struct | A declared kind of job: `Kind`, `Explain`, `Long` |
| `Jobs` | struct | The enqueuer `Kit.Jobs` returns: `EnqueueFor(ctx, u, kind, payload, opts...)`, for the kinds the manifest declares only |
| `Kit` | struct | What a module's `Start` binds through: `API`, `Job`, `JobLong`, `Jobs` (enqueue the jobs of the module's declared kinds in its unit of work), `Migrated(ctx, u, name)` (whether the database has had the module's own migration of that name), `Blobs` (the objects Stations write for its items and the reading of its stored objects), `Health`, `Clock`, `Logger` |
| `Load` | function | `Load(mods ...Module) (*Set, error)`: checks the manifests and fixes the order |
| `Manifest` | struct | `Name`, `Explain`, `Needs`, `Migrations`, `Contract`, `Records`, `Jobs`, `Blobs`, `Settings`, `Bookkeeping`, `Participant`, `Health` |
| `NewBlobs` | function | `NewBlobs(units, written) *Blobs`: the server makes it once, for `Deps.Blobs` |
| `Migrations` | struct | The migration files of a module: `FS`, `Dir` |
| `Module` | interface | `Manifest() Manifest`, `Start(ctx, *Kit) error` |
| `Set` | struct | The loaded modules: `Start`, `Names`, `Manifests`, `Fragments`, `DeclareKinds`, `Bookkeeping`, `Participants`, `BlobKinds` |
| `Setting` | struct | A declared setting: `Name`, `Explain`, `Class` |
| `Write` | struct | An object a Station that holds an item of a kind may write: `Name`, `BlobKind`, `Growing`, `MaxBytesSetting` (a field `Writes` of `ItemKind`) |
| `StartBudget` | constant | 5 seconds, the time a module's `Start` may take |
| `Started` | struct | What the modules bound: `API()`, `Ready()` |

## kernel/work

| Identifier | Kind | Meaning |
|---|---|---|
| `AtCommit` | function | `AtCommit(err) error`: the database's refusal of the commit of a unit's transaction (SQLSTATE `LWU01`) as an `*UnrecordedError`; any other error as itself |
| `Begin` | function | `Begin(ctx, Start) (context.Context, *Unit, *End, error)`: the unit of a kernel path (rule `work-mint`) |
| `Bookkeeping` | struct | A table exempt from the end check: `Table`, `Reason` |
| `Checker` | struct | The end check, read from the catalog: `Tables()`, `Unit(tenancy.Options) tenancy.Options` (the options of a unit's transaction: checked at commit, with the bookkeeping) |
| `End` | struct | The kernel path's hold on a unit: `Close()`, `Check(ctx) (changed bool, err error)` |
| `Err` | type | The error type of the part; match with `errors.Is` |
| `ErrBadStart` | error | `Begin` without what a unit needs, in a unit's transaction, or on a transaction not bound with `Checker.Unit` |
| `ErrBookkeeping` | error | A declaration of bookkeeping that is not allowed |
| `ErrNotMarked` | error | A table or partition behind the wall whose triggers differ from those `kernel.wall` gives it, or a function of the check that differs from the kernel's migration |
| `ErrNotYourKind` | error | `Record` of a kind of another module |
| `ErrReadOnly` | error | `Record` in a read-only unit |
| `ErrUnitEnded` | error | A use of a unit, or of its transaction, after its work |
| `ErrUnrecorded` | error | The transaction wrote a checked table and recorded nothing |
| `Erasure` | struct | A module's step of the deletion of an Organization: `Organization`, `Now`, `Do` |
| `Kernel` | struct | The unit's scope and raw transaction, for kernel parts |
| `KernelOf` | function | `KernelOf(ctx, *Unit) (context.Context, Kernel, error)`: the `Kernel` of a unit, for kernel parts only (rule `unit-kernel`) |
| `KernelBookkeeping` | function | The kernel's own bookkeeping tables |
| `Migrated` | function | `Migrated(ctx, *Unit, source, name) (bool, error)`: whether the ledger of migrations holds one, read in the unit; a module asks through `Kit.Migrated` |
| `NewChecker` | function | `NewChecker(ctx, tx, kept) (*Checker, error)` |
| `NewRef` | function | The name of a job of the long form (rule `work-mint`) |
| `Participant` | interface | `Refuse(ctx, *Unit) error`, `Erase(ctx, *Erasure) (bool, error)` |
| `Participate` | function | `Participate(module, Participant, clock.Clock) tenancy.Participant` |
| `Ref` | struct | A job of the long form: `Organization`, `Job`, `Kind`, `Attempt`, `Scope` |
| `Start` | struct | What a kernel path says about a unit: `Scope`, `Tx`, `Module`, `ReadOnly`, `Recorder`, `Checker`, `Clock` |
| `Unit` | struct | `Err`, `Organization`, `Slug`, `Tx`, `ReadOnly`, `Actor`, `Call`, `Module`, `Now`, `Record` |
| `UnrecordedError` | struct | `ErrUnrecorded` with the `Tables` that were written and not recorded, sorted |
