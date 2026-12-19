package faces

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Page splits the answer of a list command into its items and the cursor of the next page, which is empty on the last.
func Page(body []byte) (items []json.RawMessage, next string, err error) {
	var page struct {
		Items []json.RawMessage `json:"items"`
		Next  *string           `json:"next_cursor"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err = dec.Decode(&page); err != nil {
		return nil, "", fmt.Errorf("faces: the answer is not a page: %w", err)
	}
	if page.Next != nil {
		next = *page.Next
	}
	return page.Items, next, nil
}

// Joined is the one answer made of the items of several pages: a page with no cursor.
func Joined(items []json.RawMessage) ([]byte, error) {
	if items == nil {
		items = []json.RawMessage{}
	}
	out, err := json.Marshal(struct {
		Items []json.RawMessage `json:"items"`
	}{items})
	if err != nil {
		return nil, fmt.Errorf("faces: the pages cannot be joined: %w", err)
	}
	return out, nil
}

// Lines writes each item on a line of its own, as compact JSON.
func Lines(items []json.RawMessage) ([]byte, error) {
	var b bytes.Buffer
	for _, item := range items {
		var one bytes.Buffer
		if err := json.Compact(&one, item); err != nil {
			return nil, fmt.Errorf("faces: an item is not JSON: %w", err)
		}
		// Each line is cleaned by itself: the line ends are the ones written here, and any other control character is escaped.
		b.Write(CleanJSON(one.Bytes()))
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}
