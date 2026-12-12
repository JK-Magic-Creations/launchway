# Glossary

The terms used on this site, in alphabetical order. One name is used for each concept.

### Application login
The database login the running program uses. It can read and write information, but it cannot change the shape of the database. See [Login](#login).

### Badge
The label on a page that gives the maturity of an area: Available (on the main branch and covered by the checks), In review (written, on a branch), In development (being written now) or Next (nothing written yet).

### Branch
A separate line of work in a project, where changes can be tried without touching the main text. See [the code-hosting screens](concepts/web-app.md).

### Card
A small panel on the home page that answers one question, such as what needs your attention. You can rearrange cards and click one to see more.

### CEL
The Common Expression Language, the single language Launchway uses for small rules and conditions. See [the expression language](concepts/expressions.md).

### Cell
The `Cell` type of the tenancy part: a name plus the database pools it uses. An Organization records the name of its home cell. See [multi-tenancy](architecture/tenancy.md).

### Change
An edit to a program.

### Commit
One saved change in a project's history, with a note about who made it and why.

### Expression
A short rule that works out one value from other values, such as whether a change is on a release branch.

### Fence
A number that grows each time a job is taken. A worker with an out-of-date number cannot save its work. See [the job queue](concepts/job-queue.md).

### Fencing token
A number that grows each time a job is claimed. A worker holding an out-of-date number cannot record a result. See [the job queue](architecture/job-queue.md).

### Function
A named tool inside the expression language, such as one that checks whether text starts with some other text.

### Fuzzer
A tool that makes a great many odd inputs, to find the ones that make a program crash.

### Gate
One automatic check that every change must pass. If a gate fails, the change is stopped. See [gates and the judge](concepts/quality-gates.md).

### Generated code
Code written by a tool from a description, instead of by hand.

### Home package
The single carefully written place that is allowed to do a risky thing, such as waiting, reading the clock or starting another program. Everywhere else is refused.

### Job
A piece of work that runs in the background, later, so that nobody has to wait for it.

### Judge
The program that runs the gates using the rulebook of the main version, so a change cannot loosen the rules it is judged by.

### Kernel
The small, stable core that every module builds on: the packages under `kernel/`. It holds no product features. See [the architecture overview](architecture/index.md).

### Lease
The right to run a job for a limited time. If the worker stalls, the lease runs out and another worker takes over.

### License
The legal permission to use a piece of software.

### Lock
A mark that says someone is using something, so others wait their turn.

### Login
A key that lets a program into the database, with set powers. Launchway uses three: owner, application and read.

### Main version
The official, accepted copy of the code. Changes are added to it only after they pass.

### Merge
To add approved changes to the main text.

### Meter
The price and limit placed on how much work one rule may do.

### Migration
A numbered file that changes the shape of the database. It is applied in order and never edited afterwards.

### Module
The way a feature is packaged. It uses the kernel and never another module's insides.

### Organization
One customer: a company, a team or a person. It owns its information, and no other Organization can see it. See [the wall](concepts/tenancy.md).

### Owner login
The database login that can change the shape of the database. It is used for migrations and nothing else.

### Pipeline
Automatic steps that test and package a change. In this repository the pipeline runs the gates.

### PostgreSQL
The database Launchway uses. It is free and widely trusted.

### Preview data
Seeded, in-memory data that the web application answers its own requests with, because no real server is connected. A permanent marker says so. See [the web application](architecture/web-app.md).

### Protected path
A file or folder that cannot be changed without the owner's approval, such as the rulebook.

### Pull request
A request to add a branch's changes to the main text. It asks a second reviewer to read the change first.

### Query
A question or an instruction sent to the database.

### Queue
A line of jobs waiting to be done.

### Read login
The database login that can only read information, used for reports.

### Repository
A project's whole body of code, with its full history.

### Review
A second reviewer reading a change, leaving comments, and approving it or asking for more work.

### Row
One entry in a table of information, like one line in a spreadsheet.

### Row-level security
A database feature that limits which rows a connection can see or change. The wall is built on it.

### Rulebook
The file that lists the rules the gates enforce and which paths are protected.

### Scope
A value that names one Organization. Only the kernel can make one, and a function that needs one must ask for it.

### Secret
A password or key that must stay private.

### sqlc
The tool that turns database questions written as forms into safe, typed code.

### Suspended
Paused. Information can still be read, but not changed.

### Test
A small experiment that checks that a piece of code does what it should.

### Timeout
A limit on how long something may take.

### Transaction
A group of changes to the database that all succeed together or not at all.

### Wall
The separation that keeps each Organization's information apart, enforced by the database itself.

### Web application
The web interface: TypeScript, React and Vite, with a dashboard of cards, Projects, repository pages and pull requests. See [the web application](concepts/web-app.md).

