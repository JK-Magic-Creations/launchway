# The expression language

<Status s="review" />

An expression is a short piece of text that works out one value from other values. It is how a person will say "only on release branches" or "fail unless the score is above 80" without writing a program. The product has exactly one expression language: CEL, the Common Expression Language.

## Two phases

```mermaid
%% alt: Text is checked when saved, which gives a checked expression or problems with line, column and message. A checked expression is evaluated later with real values and gives a value or an error.
flowchart LR
  T["Expression text"] --> C{"Check<br/>when saved"}
  C -->|"problems"| P["line, column, plain message,<br/>a suggestion where cheap"]
  C -->|"well formed, right kind of answer,<br/>cheap enough"| K["Checked expression"]
  K --> E["Evaluate<br/>with real values"]
  E --> V["a value"]
  E --> X["or an error that says what to do"]
```

Checking happens when a person saves the expression, so mistakes are found at once and shown in plain words. Evaluation happens when it runs, with real values.

## What an expression can and cannot do

An expression has no loops that run forever, no variables that change, and no way to read a file, call the network or ask the time. Everything it can use is written in it or handed to it. The same values always give the same answer. Every use of expressions (a surface) lists the values it exposes, with their types, and the kind of answer it needs. Memory, time and size are limited, and the limits are checked when it is saved.

## One language, enforced

No other template or scripting engine may appear in the code. A check refuses them, and refuses importing the CEL library anywhere except the one package that owns it.

The [expression reference](../reference/expressions.md) lists every function and is generated from the code.
