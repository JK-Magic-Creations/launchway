# Vocabulary

<Status s="built" />

One name for each concept, everywhere. The [glossary](../glossary.md) defines the terms. A check reads the words of record and fails on a British spelling or a shorthand.

| Word | Means | Not |
|---|---|---|
| Organization | The unit that owns data | tenant, `org`, account |
| repository | One Git repository | `repo` |
| pull request | A proposed change that is reviewed before it is merged | merge request |

The "Not" column lists the words this site avoids for the same idea, so that readers meet one name per concept.

## Spelling

The site uses American spelling, such as "license" and "catalog".

## How the check works

`npm run check:vocabulary` reads every page, ignores code, and fails on a British spelling, a shorthand such as `repo`, or text that must not appear on a public page. Add a word to `docs/vocabulary.json` when a part lands and introduces a new concept.

The vocabulary grows when a part lands.
