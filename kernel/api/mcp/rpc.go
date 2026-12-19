package mcp

import (
	"bytes"
	"encoding/json"
)

// The JSON-RPC 2.0 error codes the endpoint answers with.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

// message is one JSON-RPC 2.0 message as it is read: a request (an id and a method), a notification (a method), or an answer of the
// client (a result or an error, which a server of this kind has nothing to do with).
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

// rpcError is the error object of an answer.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// answer is a JSON-RPC answer. The message of an error is a fixed text of this package and never anything a caller or a tool wrote.
type answer struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func fail(id json.RawMessage, code int, text string) answer {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return answer{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: text}}
}

func succeed(id json.RawMessage, result any) answer {
	return answer{JSONRPC: "2.0", ID: id, Result: result}
}

// kind says what a message is.
type kind int

const (
	kindRequest kind = iota
	kindNotification
	kindReply
)

// read parses the body into one message. It refuses a batch, a message that is not JSON-RPC 2.0 and an id that is neither text nor a
// number; the answer it gives for each is the one the specification gives (the id is null when it could not be read).
func read(body []byte) (message, kind, *answer) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		a := fail(nil, codeInvalidRequest, "Batches are not accepted: send one message in each request.")
		return message{}, kindRequest, &a
	}
	var m message
	if err := json.Unmarshal(trimmed, &m); err != nil {
		a := fail(nil, codeParse, "The body is not one JSON object.")
		if json.Valid(trimmed) {
			a = fail(nil, codeInvalidRequest, "The message is not a JSON-RPC 2.0 request.")
		}
		return message{}, kindRequest, &a
	}
	if m.JSONRPC != "2.0" || !idShape(m.ID) {
		a := fail(nil, codeInvalidRequest, "The message is not a JSON-RPC 2.0 request.")
		return message{}, kindRequest, &a
	}
	switch {
	case m.Method == "" && (len(m.Result) > 0 || len(m.Error) > 0):
		return m, kindReply, nil
	case m.Method == "":
		a := fail(m.ID, codeInvalidRequest, "The message has no method.")
		return message{}, kindRequest, &a
	case len(m.ID) == 0:
		return m, kindNotification, nil
	}
	return m, kindRequest, nil
}

// idShape says an id is absent, a string or a number: null and the other shapes are refused.
func idShape(id json.RawMessage) bool {
	if len(id) == 0 {
		return true
	}
	switch id[0] {
	case '"', '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return true
	}
	return false
}
