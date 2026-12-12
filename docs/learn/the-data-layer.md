# 4. The data layer

<Status s="built" />

<p class="reading-time">About 4 minutes</p>

## The idea

Every program needs a place to keep information. Customers' names, the text of their code, who approved what. That place is called a **database**. Launchway uses one called PostgreSQL.

Think of a library. Visitors do not wander the shelves and pull out books. They fill in a **request form** and hand it to the desk. The desk checks the form, fetches the book, and records it. Launchway works like that. Every question asked of the database is written on a **pre-printed form**, checked in advance, and sent through **one door**.

```mermaid
%% alt: A question is written once as a pre-printed form, and a tool turns it into safe code. The code passes through one door, the data layer, which uses one of three keys. The database holds the information.
flowchart LR
  F["A pre-printed form<br/>written once, checked<br/>before use"] --> C["Safe code<br/>made from the form<br/>by a tool"]
  C --> D["The one door:<br/>the data layer"]
  D --> K{"Which key?"}
  K -->|"owner key"| M["Changes the shape<br/>of the database"]
  K -->|"application key"| A["Reads and writes<br/>information"]
  K -->|"read key"| R["Only reads"]
  M --> DB[("The database")]
  A --> DB
  R --> DB
```

## Why it matters

Writing database questions as free text is like handwritten notes on scraps of paper. A typo can delete the wrong thing. A cleverly written message, sent on purpose can trick the system into handing over information it should not. This is a very common way real systems are broken into.

A second danger is a key that opens too much. If the program holds a key that can rebuild the whole database, then one mistake or one intruder can wipe everything out.

## How it works

**Pre-printed forms.** Each question is written once, in its own file, in the database's own question language. A tool, called a generator, turns each one into safe code. The generated code is saved with the project. A gate checks that the saved code matches what the forms produce. Writing a question in the middle of other code is refused.

**One door.** All access goes through one piece of code, the data layer. It gives every conversation with the database a time limit. A question that takes too long is stopped. Waiting for a locked item is limited. A forgotten, half-finished **transaction** (a group of changes that must all succeed together or not at all) is closed. If two requests clash, the data layer stops and reports it clearly; it retries only where the code says retrying is safe.

**Three keys.** The data layer works with three database **logins** (a login is a key that lets a program into the database, with set powers):

| Login | What it can do |
|---|---|
| Owner | Changes the shape of the database, in numbered steps called **migrations** (files that change the shape of the database, applied in order). Used for nothing else. |
| Application | Reads and writes information. It cannot change the shape of the database. |
| Read | Only reads. Used for reports. |

The data layer refuses to open the database with a key that can do more than it needs. It checks this when the server starts.

**Migrations.** A change to the shape of the database is written as a numbered file. They are applied in order, and each is recorded with a fingerprint. A file that has been used is never edited. A mistake is fixed with a new file. A checker tries every new file on a throwaway database, and refuses a file that breaks the house rules.

## How we know it works

- Each test gets its own **throwaway database**, copied from a template, so tests cannot disturb each other.
- A set of **probes** tries to give a key more power than it should have, in many sneaky ways. The data layer must refuse every time.
- The migration checker runs **every migration** on a fresh database.
- A gate refuses any question written outside the forms.

## For engineers

- [Data conventions](../data.md) is the full set of rules.
- [Add a migration, a query or a rule](../development/adding-things.md) is a step-by-step guide.
- [The gates](../gates.md) lists what the architecture check refuses.

::: tip Words we use
- **Database**: an organized store of information that a program keeps.
- **PostgreSQL**: the database Launchway uses. It is free and widely trusted.
- **Query**: a question or instruction sent to the database.
- **Generated code**: code written by a tool from a description, not by hand.
- **Login**: a key that lets a program into the database, with set powers.
- **Migration**: a numbered file that changes the shape of the database.
- **Transaction**: a group of changes that all succeed together or not at all.
- **Timeout**: a limit on how long something may take.
:::

Next: [5. Organizations and the wall](organizations-and-the-wall.md).
