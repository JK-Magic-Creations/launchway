# The judge

<Status s="built" />

A change is judged by the gates of the branch it targets, never by its own. This is what stops a change from loosening the checks it has to pass.

```mermaid
%% alt: The judge refuses an untrusted history, builds a scratch tree with the protected files as main has them and the rest as the change has them, runs main's make check there, and re-checks afterwards. The exit status is 0 pass, 1 fail, 3 pass but protected paths changed so the owner must approve, 4 main's gates failed but the change's own pass.
flowchart LR
  A["A change"] --> B["Refuse an untrusted history"]
  B --> C["Scratch tree<br/>protected files from main,<br/>the rest from the change"]
  C --> D["Run main's make check<br/>clean environment, sandbox"]
  D --> E["Re-check the protected files<br/>and the tools"]
  E --> F["Exit 0, 1, 3 or 4"]
```

## The exit status

| Status | Meaning |
|---|---|
| 0 | The verdict is pass and no protected path changed. |
| 1 | The verdict is fail, or something could not be trusted. |
| 3 | The verdict is pass, and a protected path changed, so the owner's approval is required. |
| 4 | The gates of main failed, but a protected path changed and the change's own gates pass. Only an explicit approval by the owner can accept it. |

## What is protected

The make file, the scripts, the tools, the rules file, the lint configuration, the pipeline, the attributes and ignore files, the test helpers and the page that lists the gates. The list is in the rules file under `protected`.

## Locally

`make judge` runs the judge against local main. The pipeline runs it first, taken from the target branch. See [the gates](../gates.md) for the full account.
