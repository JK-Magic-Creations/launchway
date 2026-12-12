# Start here

<Status s="built" />

This is a reading path. It explains how Launchway is designed, in everyday words. You do not need to know anything about programming, databases or Git. Read the pages in order. Each takes three to six minutes.

**This is an early rebuild. Nothing here is usable yet.** These pages explain the parts that exist or are being built now, and they say honestly which is which.

```mermaid
%% alt: The reading path in nine steps: what Launchway is, the big picture, then five parts (gates and the judge, the data layer, the wall, the expression language, the job queue), then the screens being built, then how the work is done.
flowchart LR
  A["1. What it is"] --> B["2. The big picture"] --> C["3. Gates<br/>and judge"] --> D["4. Data"] --> E["5. The wall"] --> F["6. Rules<br/>language"] --> G["7. Job queue"] --> H["8. Screens"] --> I["9. How we build"]
```

| Page | About | Badge | Reading time |
|---|---|---|---|
| [1. What Launchway is](what-launchway-is.md) | The problem it solves | Built | 3 minutes |
| [2. The big picture](big-picture.md) | The layers, and why this order | Built | 4 minutes |
| [3. Gates and the judge](gates-and-the-judge.md) | Inspections that cannot be skipped | Built | 4 minutes |
| [4. The data layer](the-data-layer.md) | Storing information safely | Built | 4 minutes |
| [5. Organizations and the wall](organizations-and-the-wall.md) | Keeping customers apart | In review | 4 minutes |
| [6. The expression language](the-expression-language.md) | Safe rules and conditions | In review | 4 minutes |
| [7. The job queue](the-job-queue.md) | Fair background work | In review | 5 minutes |
| [8. The code-hosting screens](code-hosting-screens.md) | Repositories and pull requests | Being built | 4 minutes |
| [9. How we build](how-we-build.md) | Small pieces, tested, reviewed | Built | 3 minutes |

## How each part is explained

Each of the part pages has the same five sections:

1. **The idea**, with an analogy from ordinary life.
2. **Why it matters**: what could go wrong for a real business without it.
3. **How it works**, one level deeper, with a diagram.
4. **How we know it works**: the kinds of tests, in plain words.
5. **For engineers**: where to look in the reference and the code.

Every page ends with a box of the words it uses. The [glossary](../glossary.md) has them all in one place.
