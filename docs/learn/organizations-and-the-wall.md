# 5. Organizations and the wall

<Status s="review" />

<p class="reading-time">About 4 minutes</p>

## The idea

An **Organization** is one customer: a company, a team or a person. Everything the customer makes belongs to them.

Picture one office building with a single front desk. Every company rents its own office. Each office has its own lock. The front desk does not hand out a master key. A small, separately guarded set of administrative code can work across Organizations, and ordinary code cannot reach it. A visitor who is cleared for office A cannot even see where office B is. Many companies share one building, but nobody can step into another's office.

That separation is the **wall**. In Launchway, many Organizations share the same database, and the wall keeps their information apart.

```mermaid
%% alt: A request arrives at the front desk, which binds it to one Organization. The request can then open only that Organization's office. Organization B's office stays locked. Any attempt to read or write B's information is refused by the database itself.
flowchart LR
  Req["A request from<br/>Organization A"] --> Desk["The front desk<br/>checks who you are<br/>and hands you<br/>office A's key"]
  Desk --> A["Office A<br/>open"]
  Desk -. "no key" .-> B["Office B<br/>locked"]
  Desk -. "no key" .-> C["Office C<br/>locked"]
  Req -. "tries to reach B anyway" .-> X["Refused by<br/>the database itself"]
```

## Why it matters

The worst thing a company that stores other companies' data can do is show one customer another's information. It ends trust, and often the business. Imagine a bank statement turning up in the wrong person's account.

Most systems enforce this separation in the program: "remember to only ask for this customer's rows." That depends on every programmer remembering, every time, forever. One forgotten line causes a leak.

Launchway puts the wall in the database as well. Even if a program asks the wrong question, the database says no.

## How it works

**Every row is labelled.** Every table that holds a customer's information has a column that says which Organization it belongs to. The database has a rule, called **row-level security**, that says: "this connection may see only rows labelled with *its* Organization." The ordinary key the program uses cannot switch the rule off.

**The front desk.** A program part never opens the database on its own. It is handed a connection already tied to one Organization. If the code forgets to say which Organization, it is rejected before it can ever run.

**More safeguards.**

| A part tries to... | What stops it |
|---|---|
| Read another Organization's rows | The database rule |
| Add a row labelled with another Organization | The database rule, on writes |
| Move a row to another Organization | The same rule |
| Forget which Organization it is working for | The code is rejected before it can run |
| Write while the Organization is paused or being deleted | The front desk refuses first |

**An Organization's life.** An Organization is *active*, may be *suspended* (reads allowed, writes refused), and may be *deleted*. Deleting is careful: it first stops all work, then removes the information a batch at a time, and only then marks the Organization as gone. It can stop halfway and carry on later.

```mermaid
%% alt: The life of an Organization. It starts active. It can be suspended and made active again. It can move to deleting, where all work stops and information is removed in batches. Finally it is deleted, and only a record remains.
stateDiagram-v2
  [*] --> active
  active --> suspended
  suspended --> active
  active --> deleting
  suspended --> deleting
  deleting --> deleted
  deleted --> [*]
```

## How we know it works

Any new part that stores customer information must pass the **wall suite**. It finds every table that should be walled, and then it tries to cheat. For each question the part can ask, it asks as customer A using customer B's identifiers. Every attempt must be refused. A single leak fails the test.

Other tests try to switch off the database's own safeguards, using the owner's key, and are refused. One more fills a test database with 200,000 Organizations and checks that each query uses an index, so lookups stay fast.

## For engineers

- [The tenancy API](../reference/tenancy.md) describes the names and the steps to add a walled table.
- [Data conventions](../data.md) explains row-level security and the checks.
- [How a question reaches the database](the-data-layer.md) is the page before this one.

::: tip Words we use
- **Organization**: one customer, and the owner of its information.
- **Wall**: the separation that keeps each Organization's information apart.
- **Row**: one entry in a table of information, like one line in a spreadsheet.
- **Table**: a collection of rows of the same kind.
- **Row-level security**: a database feature that limits which rows a connection can see.
- **Suspended**: paused. Information can be read, but not changed.
:::

Next: [6. The expression language](the-expression-language.md).
