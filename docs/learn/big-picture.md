# 2. The big picture

<Status s="built" />

<p class="reading-time">About 4 minutes</p>

Launchway is built in layers, like a building. The layers at the bottom are built first, because the rest stand on them. This page shows the layers and says which exist.

```mermaid
%% alt: The layers of Launchway. At the top, the code-hosting module with its screens, being built, then next. In the middle, the kernel, with its parts: data and gates built, the wall, the rules language and the job queue in review, and several parts next. At the bottom, the database.
flowchart TB
  subgraph top["Features, built one at a time on the kernel"]
    git["Hosting code with reviews<br/>NEXT, with its screens BEING BUILT"]
  end
  subgraph kernel["The kernel: what every feature stands on"]
    wall["The wall between customers<br/>IN REVIEW"]
    jobs["The job queue<br/>IN REVIEW"]
    rules["The rules language<br/>IN REVIEW"]
    data["The data layer<br/>BUILT"]
    more["File storage, the front door, keys and secrets,<br/>history of changes, the plug-in socket<br/>NEXT"]
  end
  subgraph base["The base"]
    gates["Gates and the judge: inspections for all the code<br/>BUILT"]
    db[("The database")]
  end
  git --> wall
  git --> jobs
  git --> rules
  wall --> data
  jobs --> wall
  data --> db
```

## The kernel

The **kernel** is the foundation every feature stands on. It does a few jobs that every feature needs, so that no feature has to do them again, or do them differently.

Think of the plumbing, wiring and structure of an apartment block. Each apartment is different inside. They all share the same pipes and wires.

The kernel's jobs include:

- **Storing information safely** (the data layer). Information is kept in a **database**, an organized store a program can search and change.
- **Keeping customers apart** (the wall).
- **Doing work in the background, fairly** (the job queue).
- **Understanding rules and conditions** (the expression language).

Other jobs are named, and not yet built: storing large files, the front door that programs talk to, looking after secret keys, keeping a history of who did what, and a socket that lets features plug in.

## The first feature: hosting code

The first feature to be built on the kernel is **hosting code**. This means keeping a team's programs, which are made of text, safe, showing their history, and letting colleagues review each other's changes before they are accepted.

It comes first because it is where the journey begins, and because every later feature needs somewhere for the code to live. It is also the first stage where a person can do real work.

## Why this order

Imagine building a house roof-first. It looks good on a drawing, and it falls down. Launchway is built the other way:

1. **Inspections first.** The rules that every piece of code must follow are set up before the code is written. See [gates and the judge](gates-and-the-judge.md).
2. **Safe storage next.** Everything else needs to keep information somewhere. See [the data layer](the-data-layer.md).
3. **Safety between customers.** This is hard to add later, so it is built into the base. See [the wall](organizations-and-the-wall.md).
4. **Fair background work and safe rules.** Features need these constantly. See [the job queue](the-job-queue.md) and [the expression language](the-expression-language.md).
5. **Then the first feature,** with screens people can see. See [the screens](code-hosting-screens.md).

Features are added **one at a time**. Each is discussed first, and none can reach into another's insides.

## Reading the badges

Every page on this site has a badge:

- **Built**: it exists and is covered by the checks.
- **In review**: it is written, and a second reviewer is trying to find faults in it.
- **Being built**: someone is writing it now.
- **Next**: it is the next thing to be built. Nothing is written.

::: tip Words we use
- **Layer**: one level of a building. Each layer rests on the one below.
- **Kernel**: the small foundation of shared jobs that every feature uses.
- **Feature**: something a person can do with the product, such as hosting code.
- **Module**: the way a feature is packaged. It uses the kernel and never another module's insides.
- **Database**: an organized store of information that a program keeps.
- **Review**: a second reviewer reading a change to look for faults.
:::

Next: [3. Gates and the judge](gates-and-the-judge.md).
