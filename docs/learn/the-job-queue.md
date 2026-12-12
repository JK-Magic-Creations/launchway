# 7. The job queue

<Status s="review" />

<p class="reading-time">About 5 minutes</p>

## The idea

Some work should not make a person wait. Sending a notification, cleaning up old files, checking something every night. This is **background work**. Each piece of it is a **job**.

Picture a post office counter. Customers join a line, and the clerks serve them one at a time. Now imagine one customer arrives with a hundred parcels. A bad post office serves all hundred before anyone else. Everyone behind waits all morning. A fair one serves each customer a few parcels at a time and then moves on, so the person with one letter is out in a minute.

The **job queue** is a fair counter. One customer with a hundred errands cannot hold up everyone else.

```mermaid
%% alt: Three customers share the counter. Organization A has a hundred thousand jobs but may have only a set number served at the same time. Organization B has three jobs and is served at once. Organization C is paused, so its jobs wait without blocking anyone. Several servers share the clerks' work.
flowchart LR
  A["Customer A<br/>100,000 jobs<br/>only a few at a time"] --> Q["The fair counter"]
  B["Customer B<br/>3 jobs"] --> Q
  C["Customer C<br/>paused: its jobs wait"] -. "waits" .-> Q
  Q --> S1["Clerk team 1"]
  Q --> S2["Clerk team 2"]
```

## Why it matters

Without fairness, one big customer's busy hour slows every other customer. Small customers leave. Without safety, a job might be lost in a crash. Then a customer is never told something important, or something is charged twice.

## How it works

**A job is a row in the database.** When something needs doing later, the **request** (a message asking the system to do something) writes a job *in the same moment* as the change that asked for it. Both are saved together, or neither is. If the request fails halfway, the job never existed. If it succeeds, the job will run, even if the computer restarts first.

```mermaid
%% alt: A request saves a job in the database together with its change. A clerk finds it, takes a lease, runs the work, and saves the result and deletes the job in one step. If the clerk fails, the lease runs out and another clerk takes over.
sequenceDiagram
  participant R as Request
  participant D as Database
  participant C as A clerk
  R->>D: save the change and the job together
  C->>D: look for waiting work
  C->>D: take the job, with a lease
  C->>C: do the work
  C->>D: save the result and delete the job, in one step
```

**Leases and fences.** A clerk takes a job with a **lease**, like borrowing a library book for a set time. A clerk who stalls, loses the lease, and another clerk takes over. Each time a job is taken, it gets a bigger number, called a **fence**. A clerk that wakes up late finds that its number is out of date, and cannot save anything.

**Fair sharing.** Each Organization may have only a certain number of jobs running at once, 20 by default. A paused Organization's jobs wait and do not take a clerk's time. Several **servers** (programs that do work for others) share the work by splitting the Organizations between them. If a server dies, the others take over its share.

**No waiting in line for a lock.** The request side only adds new entries. It does not hold anything the clerks need. So a customer who keeps a long request open cannot slow down anyone's jobs.

**Failure.** A job that fails waits, then tries again. The wait doubles each time, with a little random spread, so a hundred jobs that failed together do not all come back at once. After the last try, the job is marked failed and stays visible until a person decides. A job that nobody can handle is parked with the reason, never thrown away.

## How we know it works

The tests are tough, and each has a clear promise:

- **Random chaos.** Requests, server crashes, and pausing and resuming customers happen at random. Every saved job must still run exactly once in the end, and the counts must be right.
- **One big customer.** One customer has a hundred thousand jobs while many small customers have a few each. The small ones must finish about as fast as if the big one were not there.
- **A long request.** A customer keeps requests open. Another customer's jobs must take about as long as without them.
- **Speed.** One customer with twenty thousand jobs must be served at two thousand jobs a second.

## For engineers

- [The jobs API](../reference/jobs.md) describes the two packages and the rules for handlers.
- [The tenancy API](../reference/tenancy.md) explains how jobs stay behind the wall.

::: tip Words we use
- **Job**: a piece of work that runs in the background, later.
- **Queue**: a line of jobs waiting to be done.
- **Lease**: the right to run a job for a limited time.
- **Fence**: a number that grows each time a job is taken, so an out-of-date worker cannot save anything.
- **Server**: a computer program that does work for others, usually many at once.
- **Lock**: a mark that says "I am using this", so others wait their turn.
:::

Next: [8. The code-hosting screens](code-hosting-screens.md).
