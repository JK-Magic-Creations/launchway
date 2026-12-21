// Package vault keeps the named secrets of an Organization: for each entry a name, where its value is kept (a kind of store, the store's
// name on a Station, a key and a field) and what it is for. It never holds a value, in a row, a ledger entry, an answer or a log. A
// pipeline names an entry; a Station of the Organization reads the value from the store the entry names. The rules of an entry and of a
// binding are the pure package modules/vault/rules.
package vault
