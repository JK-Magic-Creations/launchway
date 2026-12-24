---
title: "Variables"
level: how-to
status: in-development
question: "How do I give runs a value by name, for an Organization or a Project?"
---

# Variables

**Question.** How do I give runs a value by name, for an Organization or a Project?

A **variable** is a name with a value of type `string`, `number` or `boolean`. It is set on the Organization or on a Project, for every environment or for one.

**A variable is never a secret.** Every member who sees the level reads it, and a value that looks like a credential is refused. Keep secrets in a secret store and name them under a pipeline's `secrets`.

## Which value wins

1. The Project's value over the Organization's.
2. At each level, the environment's own value over the one for every environment.
3. A value the Organization **locked** wins over all of them, and no Project can set the name.

A name keeps the type the Organization gave it. Names begin with a letter or `_`; those that begin `LAUNCHWAY_` are Launchway's own.

## Who may change what

| Permission | Roles | Allows |
|---|---|---|
| `variables.read` | every member role but billing | Reading variables and their history. |
| `variables.write` | maintainer, owner | Setting and deleting a Project's variables. |
| `variables.manage` | owner | Setting, deleting, locking and unlocking the Organization's variables. |

Every change is in the records, with who made it, and the earlier values are in the variable's history. A set that leaves the value as it was adds nothing to the history.

## Set and read them

The API is under `/v1/organizations/{organization}/variables` and `/v1/organizations/{organization}/projects/{project}/variables`; the command line and the tools endpoint have the same operations, by the same names. A Project's list gives each name's value in force and every value set for it.

A value can be marked for trusted runs only (`trusted_only`). A run for a pull request is untrusted and is given no variable at all, marked or not ([below](#give-a-run-its-inputs)). No other run is treated as untrusted, so the mark changes nothing today.

## Give a run its inputs

A pipeline declares [inputs](../reference/pipeline-file.md#an-input-inputsname), and a step reads each as a variable of its environment, quoted as in `"$LAUNCHWAY_INPUT_REGION"`. A value comes from the start, else from the variable `from:` names, else from the input's default.

Start a Flight with values, on the API, the command line or the tools endpoint:

```json
{"ref": "main", "inputs": [{"name": "target", "value": "prod"}]}
```

Whether the values fit is known once the definition has been read at the ref. A Flight whose inputs do not fit, or that lacks a required one, fails with the cause `inputs_refused` and says which. A push gives no values, so a pipeline a push starts needs a `from:` or a `default:` for every required input. A run for a pull request takes the defaults only: no variable and no value of a start reaches what is proposed there.

`from:` reads the value in force for the Project the pipeline is in: the Project's over the Organization's, unless the Organization locked its own.

A repeat of a Flight runs with the same values and reads no variable again. It keeps them even when a variable was changed or locked since.

A Flight shows its inputs when you read that one Flight; the list of Flights leaves them out. A value shaped like a credential is refused.

Deleting a Project deletes its variables and their history. A variable's history holds the newest 100 changes of its value.

## Not yet

- A variable's value for one environment reaches no run: a run has no environment yet.
