# Glossary

The terms the pages of this site use, in alphabetical order. One name for each concept. The [vocabulary](reference/vocabulary.md) page lists the words of record.

### Application login
The database login the server connects as. It reads and writes rows, runs no DDL, and cannot turn off row-level security. See [data conventions](data.md).

### Badge
The label at the top of a page about a part: Built (on main), In review, or Designed, not built. See [status](start/status.md).

### CEL
The Common Expression Language, the one expression language of the product. See [the expression language](learn/expression-language.md).

### Command
A program that starts the kernel with its modules. Nothing imports a command. Today there is one: a placeholder server.

### Fence
A number that grows with each claim of a job. A worker holding an old fence cannot write. See [the job queue](learn/jobs.md).

### Gate
One check that every change must pass. `make check` runs them all, and every gate blocks. See [the gates](gates.md).

### Home package
The one package that is allowed to do a dangerous thing, such as waiting, reading the clock or starting a process. Everywhere else is refused by a check.

### Job
A unit of background work kept as a row in the database. See [the job queue](learn/jobs.md).

### Judge
The script that runs the gates of the main branch over a change, so the change cannot weaken them. See [the judge](learn/the-judge.md).

### Kernel
The small, stable base that every feature stands on. See [how the kernel fits together](learn/architecture.md).

### Lease
The right to run a job, held for a limited time and renewed while the handler runs.

### Login
A database role the code connects as. There are three: owner, application and read.

### Migration
A numbered `.sql` file that changes the database. It is recorded in a ledger and never edited after it is merged. See [adding things](development/adding-things.md).

### Module
A folder under `modules/` that adds one feature by using the kernel. A module never imports another module. There are none yet.

### Organization
The unit that owns data. No Organization can see or change another's rows. See [the wall](learn/the-wall.md).

### Owner login
The database login that runs migrations and owns the tables.

### Preview back end
A stand-in server of made-up data used to build web screens before the real server exists. See [the web shell](learn/web-shell.md).

### Protected path
A file or folder that a change may not alter without the owner's approval, such as the make file, the scripts and the rules.

### Pull request
A proposed change to a repository, reviewed before it is merged.

### Read login
The database login that only reads rows.

### Repository
One Git repository.

### Round
The way a job server looks over the Organizations for waiting work and shares the workers fairly.

### Row-level security
A PostgreSQL feature that limits which rows a login can see or change. The wall is built on it.

### Scope
A value that names one Organization, made only by the kernel and required by a module's functions.

### sqlc
The tool that turns the `.sql` query files into typed Go code.

### Surface
A named place where expressions are used, with the values it exposes and the kind of answer it needs.

### Wall
The separation between Organizations, enforced by the database. See [the wall](learn/the-wall.md).

### Web shell
The frame of the web interface. See [the web shell](learn/web-shell.md).
