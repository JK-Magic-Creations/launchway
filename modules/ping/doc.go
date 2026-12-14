// Package ping is the smallest module: it proves the module interface (a manifest and a start) and is the worked example of the API
// guide. It answers whether the server is there (ping, open to everyone), who the caller is inside an Organization (whoami, with
// an ETag), and repeats a message back (echo, which takes an idempotency key). Each echo is kept in the module's one table,
// ping.echoes (its length and time, never its message), and recorded in the ledger, so the module is also the smallest example of
// a module with tables: the server applies its migration, the wall suite holds its table, and the deletion of an Organization
// erases its rows.
package ping
