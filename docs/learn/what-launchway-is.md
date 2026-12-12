# 1. What Launchway is

<Status s="built" />

<p class="reading-time">About 3 minutes</p>

Launchway is software for software teams. It helps a team get the programs it writes from a person's keyboard to real customers, safely and without drama. It is being rebuilt from the foundation, and **nothing in it is usable yet**.

```mermaid
%% alt: A journey in six steps from a person writing code, to storing it, checking it, building it, releasing it and running for customers. Launchway is meant to cover every step so that nothing is passed by hand.
flowchart LR
  A["A person<br/>writes a change"] --> B["The change<br/>is stored and shared"] --> C["It is reviewed<br/>by colleagues"] --> D["It is checked<br/>and tested"] --> E["It is packaged<br/>and released"] --> F["Customers<br/>use it"]
```

## The problem

A program is a long list of instructions written by people. People change it all the time. A bank's app, a shop's website and a hospital's booking system are all changed every week, sometimes every hour.

Each change must travel a long road before customers get it. We will call that road the **journey**. Someone writes the change. It is stored and shared with colleagues. Colleagues read it. It is tested. It is packaged. It is put in front of customers.

## What goes wrong without a system

Think of a restaurant kitchen with no order slips. Orders are shouted. Some are forgotten. Nobody knows who cooked what.

Software teams without a system have the same troubles:

- A change reaches customers without anyone else having read it.
- Tests are skipped when people are in a hurry.
- Nobody can say which version of the program customers are using.
- A mistake in one place spoils something far away, and nobody can trace it.
- A person who leaves takes the only knowledge of how things are released.

A small mistake can cost a lot. A customer might see another customer's information. A shop's checkout might stop working on the busiest day of the year.

## Where Launchway fits

Launchway is meant to be the order-slip system for the whole journey. The plan is to cover these areas in one product:

- **Hosting code.** Keeping the program's text safe, with its full history.
- **Pipelines.** Automatic steps that test and package a change.
- **Shared parts.** Reusable pieces so teams do not copy the same work.
- **Storing results.** A place for the finished packages.

One team can run it on its own computers. Others will be able to use it as a service. Every feature is free to everyone. The paid part is support.

## What exists today

Only the foundation. A foundation is the part of a building you never see, but everything stands on it. This site explains the foundation first, because everything else depends on it being right.

The next pages explain what the foundation is made of, and why it is built before anything else.

::: tip Words we use
- **Program**: a list of instructions that a computer follows.
- **Change**: an edit to a program.
- **Customer**: a person or a company that uses the program.
- **Journey**: the road a change travels, from a keyboard to customers.
- **Pipeline**: automatic steps that test and package a change.
- **Package**: to bundle a program so that it is ready to be installed and used.
- **Foundation**: the base that every later part stands on.
:::

Next: [2. The big picture](big-picture.md).
