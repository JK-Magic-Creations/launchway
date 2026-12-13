// Package ping is the smallest module: it proves the module interface (a manifest and a start) and is the worked example of the API
// guide. It answers whether the server is there (ping, open to everyone), who the caller is inside an Organization (whoami, with
// an ETag), and repeats a message back (echo, which takes an idempotency key). It owns no table.
package ping
