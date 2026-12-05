package engine

// The online and contract migrations of this build, numbered, in the same sequence as migrationList: together they must number from 1
// in a row (mergeOnline puts them in order and assembleMigrations refuses a gap or a duplicate). A line here is the whole of
// registering one; see online_kinds.go for what the kinds are and docs/development/migrations.md for how to write one.
//
// None has shipped yet: the first conversion of a table's key is the next change to this list.
var onlineList = []listedOnline{}
