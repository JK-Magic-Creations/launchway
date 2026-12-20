---
title: "Inventory"
level: architecture
status: in-development
question: "How does the platform keep the Products an Organization runs and the facts of each Project, and how does it list Projects so a person can find the right one?"
---

# Inventory

**Question.** How does the platform keep the Products an Organization runs and the facts of each Project, and how does it list Projects so a person can find the right one?

**In short.** A **Product** is the upper record of what an Organization runs: a name, a description, who is accountable for it for the business and how important it is. A **Project** is the kernel's folder; the inventory adds facts to it (what it is for, who owns it, which group supports it, how important it is, which Product it is part of, its tags and links) and never makes a second kind of Project. The Projects page reads one searchable list of Projects, filtered and paged, and a click on a Project reads its facts.

::: warning In development
Built: Products, the facts of Projects, stars, the searchable list of Projects, the identifier schemes an Organization defines with the identifiers Products and Projects carry, custom fields with their typed values, and the names an Organization gives the levels. They are served by the API with the permissions `inventory.read`, `inventory.manage` and `inventory.configure`. Health, components, runs, security results and graph fields are not in the list yet: the list answers only what is true today.
:::

**Up:** [Architecture](../index.md)  
**Down:** [Projects](../projects/index.md) · [Modules](../modules/index.md) · [The software graph](../graph/index.md)

## Problem and scope

An Organization that runs software needs one place that says what it runs, who answers for each part and how the parts group. It must work with no setup for one person, and it must bend to the shape of a large company where an application service has an identifier and everything under it (repositories, environments, servers, service accounts, directory groups) is tied to that identifier. The inventory therefore keeps facts on the Projects the kernel already has, groups Projects under Products, and keeps lists of external identifiers that an Organization defines for itself.

In scope: Products, the facts of Projects, stars, the Projects list with its search and filters, identifier schemes and the identifiers on Products and Projects, definitions of custom fields and their values, and the names an Organization gives the levels. Out of scope here: the health, activity and security of a Project (they are filled in by the modules that see them), components and relationships, connections to other inventory systems, and evidence packs.

| Who | What they get |
|---|---|
| One person | Every Project is listed at once, with no Product and no facts to type. The default Project is listed as "No project yet". |
| A team | Products that group Projects, an owner and a support group on each Project, tags, links, stars for the Projects a person comes back to, and a search over all of it. |
| A large company | The same, with Products and Projects carrying the identifiers its other systems use (an asset id, a service number), each kind of identifier defined by the Organization with the pattern its values follow and whether a value belongs to one record only, and fields of its own with a type, choices, a rule on who may set them and whether a value is required. Screens call the levels what the Organization calls them. |

## Invariants

| Id | Property | Held by | Test that must fail it | Status |
|---|---|---|---|---|
| INV-1 | There is one concept of Project: the kernel's. The inventory keeps facts keyed by the Project's id and never makes a Project. | Facts table keyed by the kernel Project id; the Project is read through the kernel's register on every call. | Ask for the facts of an id the kernel does not know: not found. | Building |
| INV-2 | Everything is walled per Organization: every table is behind the wall, every query names the Organization, and an id of another Organization names nothing. | `kernel.wall` on every table; the wall suite. | Read, change or star a Project or Product of another Organization: not found. | Building |
| INV-3 | A Project nobody described is still listed, under no Product, and the default Project is listed as "No project yet". | The list with no filter reads the kernel's index of paths and adds facts where there are any. | List an Organization that made nothing: the default Project is there. | Building |
| INV-4 | A fact a person wrote is marked as manual, and only what the platform fills in on its own is marked as default, so a later automatic fill never replaces a person's value. The platform fills in nothing today: an owner stays empty until a person sets it. | The `source` column of each fact row. | Describe a Project as a person: the facts are marked manual. | Building |
| INV-5 | A page of any list costs the page, whatever the Organization holds, and no filter or search is refused for matching a lot. A list selected by facts walks the index of one kind of fact in the order of the paths kept beside each fact (keyset by path and id), and probes the others; a search names words, each an index range. A call looks at no more than a scan budget of entries of the one index it walks (the setting `max_entries_scanned_per_list`, 2,000 by default, and at least ten for each row asked for), so filters that together select few Projects or none cost the budget, not the size of the index. | Paths kept in `project_facts`, tags, stars, identifiers, values and `search_terms`, each indexed by the path; the statement stops its walk at the budget. | A Product, a tag and a word that select ten thousand Projects page through in order, none twice, none missed; a rare word reads a handful of rows; a Product and a tag with thousands of Projects each and almost none in common read at most the budget, and following the cursors finds every match once. | Building |
| INV-6 | A star is a person's own bookmark: only a person makes one, no one else sees it, and a person holds at most the setting's number of them. Stars leave no entry in the ledger, which would be a browsable list of who starred what. | The member id on each star; the setting `max_stars_per_person`; the table is declared bookkeeping with that reason. | Star as a service: refused. | Building |
| INV-7 | Every change leaves an entry in the ledger that names the fields, never the values, in the same transaction. | The unit of work and its end check. | Change the facts of a Project and read the entry: it names the fields only. | Building |
| INV-8 | There is no single identifier column. A record carries a list of identifiers, each of a scheme the Organization defined; a value is checked against its scheme (the levels it is for, its pattern, whether the scheme is retired), and where a scheme asks for a value held once, the database refuses a second holder, whatever the order of two writers. | A partial unique index on Organization, scheme and value. | Ten writers of one value at once: one holds it. | Building |
| INV-9 | A custom field is defined for a level with a type; a value is checked against the type on every write, a required field keeps a value, a field only the owner may set is refused to anyone else, and a retired field keeps its values and takes no new one. | The definition is read in the unit of every write; one value per record and field is a unique index. | Set a choice outside the choices, or an owner's field as another person: refused. | Building |
| INV-10 | The names of the levels belong to the Organization and change only the words a screen shows; the names of the fields of the API do not change. | A table of names per Organization and level, read through one operation, with defaults when none is given. | Name a level in one Organization: another still reads the defaults. | Building |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Module | `modules/inventory` | The manifest, the contract, the records and the handlers. |
| Tables | `modules/inventory/migrations` | Products, facts of Projects, tags, stars. |
| The kernel's list | `kernel/projects` (`Units.ListIn`) | Reads the Projects of the Organization in the order of their paths, restricted to ids, or to a text in the path, or to a state. |

## Mechanism

With no filter, the list is a range of the kernel's index of paths. With a filter (Product, owner, tag, stars, identifier, custom field), one statement walks the index of one kind of fact, in the order of the path kept beside each fact, and probes the others by the Project's id; the kernel then returns the Projects of the page, by primary key. The kind walked is the one that selects the fewest Projects: with two or more filters given, the module counts each one in its own index up to 1,000 entries (at most 1,000 entries of each filter, and nothing at all when one filter is given) and walks the smallest; filters that all select more than 1,000 go by a fixed order (stars, identifier, field, Product, owner, tag, word). The Product and the owner have indexes of their own, so a rare Product with a tag every Project has reads the rare Product's rows, not the tag's. A search takes up to three words and finds a Project that has all of them among the words of its path, the name of its Product, its tags, its support group and its description; each word of the search is a whole word or its first two to twenty characters, because every word of a Project is kept with its prefixes of two to twenty characters as rows of `search_terms`, at most 300 rows for a Project (whole words first, then prefixes from the shortest), and a lookup is an exact match on the term in the order of the paths. The rarest word is walked and the others probed. One word also finds the paths that start with it, by the kernel's index. A search word of one character, one of more than forty, and a text with no letter or digit are refused with a reason: a word dropped without a word would list every Project.

Every copy of a path (beside the facts, tags, stars, identifiers, values and words) is kept as `bytea`, as the kernel keeps its own, so no collation of the database can order two copies differently and a keyset that continues after a path means the same in the database, in the kernel and in the module's own merge of a search; the cursor of a list selected by facts or by words holds the path and the id. Every Project of a page is read again from the kernel by id, in one read of at most 500, so the path and the state shown are the current ones, a Project that is gone is kept as a row with no Project (so a page ends where the index ended) and is not shown, and none is shown twice. The module reads the facts, tags, Products and the caller's stars of the page's Projects with one statement each, never one per Project.

The path kept beside a fact is written with every write of the facts of the Project, so it is as old as the last of them: a Project renamed or moved keeps its old place, and the words of its old path, in a list selected by facts or words until its facts are written again (the next section says how that ends). The name of a Product is a word of each of its Projects: a Project that changes Product has the new name's words, and a rename of a Product is always immediate. For a Product with 50 Projects or fewer the words and paths of its Projects are rewritten in the rename's own transaction (so a request never writes more than a few thousand rows while it holds the Product's row); for more, a background job of the module (`inventory.product_words`) rewrites them in batches of 50 by path, each batch in its own transaction that also queues the next from the position where it ended, so a crash between batches resumes and a batch run twice does the same work. A batch begins by writing the Product's row (which also marks its progress), and a rename locks that row from its start to its commit, so a rename never commits between a batch's read of the name and the batch's commit: whichever came second waits, and a batch that finds the count of renames moved does nothing. A job that fails past its attempts or is lost does not leave the words pending for good: a sweep (`inventory.product_words_sweep`), queued with the rename and again by itself every five minutes while any Product's words are pending, queues from the first Project any Product that has made no progress for fifteen minutes, and records that it did; it ends when nothing is pending. The Product reads `words_pending: true` until the last batch is done, and a search by the new name may miss some of its Projects meanwhile (a page can show "search is catching up"). A newer rename supersedes the job of an older one, which then does nothing. A page asked for a state may hold fewer items than the limit while more follow, because the state is read from the kernel after the index has chosen the page.

The walk has a scan budget. The statement looks at no more than `scan_limit` entries of the index it walks, in order after the position, probes each against the other filters and returns the matches, and, after them, the last entry it looked at with how many it looked at. When the matches fill the page the walk stopped early and the cursor is the page's last row, as always. When the budget ran out first the page is short (it may be empty) and the answer says `partial: true` and gives a `next_cursor` that holds the path and the id of the last entry looked at, whether it matched or not, so following the cursors visits every entry once and finds every match once. The budget is the setting `max_entries_scanned_per_list` (2,000 by default) or ten for each row asked for, whichever is more; the index the walk goes by is read for exactly the budget at most; a probe that misses reads nothing, and a probe that finds the Project reads one row, so a call reads at most the budget plus two rows (one for each other word a search names, three words at most) for each row it returns, and never the rows of the whole kind. A search by words alone is cut the same way: the rows found by the path prefix beyond the last entry the word's walk looked at are left for the page after it.

An identifier or a custom value is written in the same unit as the facts it belongs to. A list filtered by an identifier or a field walks the index of that value when it is the smallest, and probes it otherwise, so a filter costs what it matches and not what the Organization holds.

The owner of a record stays empty until a person names themself; only the owner changes it after that, and nobody else can be named until the members of an Organization can be looked up. When the owner has left, a holder of `inventory.configure` clears the owner or takes the ownership with four operations of their own (`inventoryClearProductOwner`, `inventoryTakeProductOwnership`, `inventoryClearProjectOwner`, `inventoryTakeProjectOwnership`), each with a required reason, and the ledger names who did it, the reason and the owner there was. A change is made at the version that was read: the answer of a read carries an ETag, the change sends it in `If-Match`, and a stale one is refused.

## Data model

| Table | Holds | Key |
|---|---|---|
| `inventory.products` | The Products of an Organization. | Organization, id; short name unique in the Organization. |
| `inventory.project_facts` | What the inventory says of a Project of the kernel. | Organization, Project id. |
| `inventory.project_tags` | The tags of a Project, one row each. | Organization, tag, Project id. |
| `inventory.stars` | The Projects a member starred. | Organization, id; one per member and Project. |
| `inventory.level_names` | The words an Organization uses for its levels. | Organization, id; one per level. |
| `inventory.identifier_schemes` | The kinds of identifier an Organization defines. | Organization, id; key unique in the Organization. |
| `inventory.identifiers` | The identifiers of Products and Projects. | Organization, id; unique per record, scheme and value, and per scheme and value where the scheme asks for it. |
| `inventory.field_definitions` | The custom fields an Organization defines. | Organization, id; unique per level and key. |
| `inventory.field_values` | The values of custom fields, as canonical text. | Organization, id; one per record and field. |

## Failure modes

| Failure | What happens |
|---|---|
| A search finds more Projects than a page holds | The page is full and carries a cursor to the next. |
| A Project is archived | Its facts are read and not changed. |
| A Product is archived | It keeps its record and its Projects and takes no more. |
| A scheme or a custom field is retired | Its values stay on their records and are shown; no new value is given. |
| A Project is deleted in the kernel | Its facts, stars, words, identifiers and values stay in the tables, are never shown (the page reads the kernel again) and are removed by the Organization's deletion; a unique identifier value it held stays held until the fix below. |
| A Project is renamed or moved in the kernel | The list shows its current path and state; its place in the order and the words of its old path lag until its facts are written again. |

## Trade-offs

Facts are kept in a table of their own, not in the kernel's Project row, so the kernel stays small and a module can be left out. The price is that the path is copied beside each fact and can be out of date. A search finds the start of a word by storing each word's prefixes as rows (up to 300 rows for a Project), which makes a write of facts heavier and a search an exact lookup; a search for the middle of a word finds nothing.

## Known limits and the fix

Known limits, today:

- An owner can be only the person who acts: the members and groups of an Organization cannot be looked up by a module yet, so no other person is named an owner, and a field of the type person or group takes no value. Both wait for the lookup. Until then a holder of `inventory.configure` can clear an owner who left, or take the ownership.
- Required fields and identifiers are held when a Product is made and are not taken off; they are not enforced on records that were there before, which waits for the completeness rules.
- The copies of a Project's path go stale on a rename or a move, and orphan on a delete. The list is safe meanwhile (it reads each row's current path and state from the kernel, drops a Project that is gone and shows none twice), but the order of a list selected by facts or words and the words of a renamed path lag until the facts of the Project are written again. A unique identifier a deleted Project held stays held. A member who leaves leaves their owner and star references.
- A Project nobody described has no search words: it is found only by one word that starts its path (the kernel's index), and not by two words or by a word with a filter.
- Words are the ASCII letters and digits after lowercasing: text in other scripts has no words and is not searchable yet, and a search for it is refused. A word is found by its first two to twenty characters; a word of more than twenty characters is found by itself or by its first twenty.
- After the rename of a Product with more than 50 Projects, a search by the new name (and by the old one, which still finds some) lags until the job is done; the Product says so with `words_pending`.
- The module declares one kind of resource, for the components a person will add by hand to a Project, so that it is given the kernel's register of Projects. Nothing is placed under it yet.
- Identifiers and custom fields are for Products and Projects. Components will carry them when components are built.
- A list filters by one custom field at a time, by equal values.
- A list whose filters together select few Projects costs the scan budget, so its page may be short or empty with `partial: true`; a client goes on until `next_cursor` is absent. A sparse filter on a very large index takes many such pages to read to its end.
- Projects are all visible to everyone who may read the inventory. When a Project can be private to some members, the one read that makes a row of a list (`rowsFor`), the counts that choose the index (`DriverSizes`) and the prefix read of a search must keep only what the person asking may see; each is marked `SEAM(private-projects)` in the code, and the counts must be of the same Projects the page may show.
- The list sorts by path only. Sorting by activity needs the activity records of the pipelines, which are not built.

### The fix: hooks the kernel calls in its own transaction

The kernel will call modules in the transaction of the change itself, so a copy can never be out of date for longer than the change. Nothing of this is built yet; this is what the module needs of the kernel.

```go
// package projects
type Hook interface {
	// Created is called once for each Project the kernel makes (the default Project when it is made included), after its row is written.
	Created(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, path string) error
	// PathsChanged is called once for a rename or a move, after the Project and everything below it have their new paths: ids[i]
	// now has paths[i]. The Project itself is first. At most SubtreeLimit ids (the kernel already refuses a change of more).
	PathsChanged(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID, paths []string) error
	// Deleted is called once for a deletion, after the rows are removed, with the ids of the Project and, in a recursive deletion,
	// of everything below it: at most SubtreeLimit.
	Deleted(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) error
}
```

- **Where.** In `kernel/projects/store.go`: `Create` after `InsertProject`, and `structure` when `InsertDefaultProject` wrote its row (`Created`); `Update` after `UpdateProjectPlace` and the rewrite of the Projects below (`rewrite` and `moveBelow`), for a rename and for a move, not for an archive (`PathsChanged`); `Delete` after the rows are removed (`Deleted`). Each is called once per operation, never once per Project, and the arguments are slices in the order the kernel wrote the rows.
- **How a module registers.** A manifest field, `module.Manifest.ProjectHook projects.Hook` (nil for none). The set of modules collects them in the order `module.Load` was given the modules and hands them to `projects.Config.Hooks`, as it hands `ResourceKinds` today. Two names are added to the module surface: `projects.Hook` and `Manifest.ProjectHook`.
- **Ordering and failure.** A hook runs in the kernel's transaction, after the kernel's own writes of the operation and before the kernel records its entry; hooks run one after the other in the order of registration. An error from a hook fails the operation and rolls the transaction back, so a Project is never changed without its copies and never the other way round. A hook writes only to its own schema, does not change a Project, and fails only when the database does. The context carries the actor and the request of the operation.
- **Bounds.** `Created` is one Project; `PathsChanged` and `Deleted` are at most `SubtreeLimit` (1,000 by default), the limit the kernel already holds a move and a recursive deletion to. The module's work is set by that: a rename rewrites the six copies of the path with one statement each and rebuilds the words of at most that many Projects (at most 300 rows each, in practice far fewer); a deletion is one statement for each table. The cost is measured with a subtree of 1,000 described Projects when this is built.
- **What the module does with them.** `Created` writes the words of the path for the new Project (so one nobody described is found by every word of its path, with its prefixes, with no row of facts). `PathsChanged` writes the new path beside the facts, tags, stars, identifiers and values of each id, and rebuilds the words of each (path, Product name, tags, support group, description, from the facts the module reads for the ids in one statement). `Deleted` removes the facts, tags, stars, words, identifiers and values of each id, which releases every unique identifier value it held. The tables are declared bookkeeping with the kernel's entry as their record. The rename of a Product then also becomes the work of a bounded job, so the limit of 50 Projects goes.
- **Existing Projects.** A bounded job of the module (long form, declared in its manifest) backfills the words for Projects made before the hooks, in keyset batches of 500 by path for each Organization, one batch for each run, idempotent and resumed from a stored position; a second sweep, by id in batches of 500, removes the rows of Projects the kernel no longer has. It runs once after the hooks land and its progress is a setting a person can read.
- **Tests that must fail.** A rename and a move of a subtree of 1,000 move every copy and every word; a hook that returns an error leaves the Project unchanged; a deleted Project releases its unique identifier value to another; a Project created and never described is found by two words of its path; the sweeps leave a Project that exists alone.

