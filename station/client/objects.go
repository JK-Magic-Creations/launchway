package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
)

// The routes of the objects a Station writes for an item it holds: a log grows by parts appended at an offset, and any other object is
// sent whole, in the parts the server says, and ended with a commit. Each names the fence of the Station's claim, and the server refuses
// it at once when the Station no longer holds the item under it (a conflict): what the Station wrote under a fence it has lost is never
// read. Each part carries its SHA-256, which the server checks as the bytes arrive.

// objectCallTimeout is the longest one part's request takes, above the 15 seconds of an ordinary call: a part is up to 16 MiB.
const objectCallTimeout = 90 * time.Second

// objectName is the name of an object in a route: the grammar of the kinds' writes, which the escape makes harmless.
func (c *Client) objectPath(item uuid.UUID, name, tail string) string {
	return c.itemPath(item) + "/objects/" + url.PathEscape(name) + tail
}

// partCall sends the bytes of a part, with their SHA-256 in the header the contract names.
func (c *Client) partCall(ctx context.Context, path, rawQuery string, data []byte) ([]byte, error) {
	sum := sha256.Sum256(data)
	claims, err := c.claims(http.MethodPut, path, rawQuery, data)
	if err != nil {
		return nil, err
	}
	token, err := stationkey.Sign(c.key, claims)
	if err != nil {
		return nil, err
	}
	return c.callWithTokenWithin(ctx, objectCallTimeout, http.MethodPut, path, rawQuery, map[string]string{"Content-Type": "application/octet-stream", "X-Content-SHA256": hex.EncodeToString(sum[:])}, data, token)
}

// AppendObject appends a part to the growing object of the item, at offset, and answers how many bytes the object holds now. A part the
// object already holds at that place is kept once and answers the same.
func (c *Client) AppendObject(ctx context.Context, item uuid.UUID, name string, fence, offset int64, data []byte) (int64, error) {
	q := url.Values{"fence": {strconv.FormatInt(fence, 10)}, "offset": {strconv.FormatInt(offset, 10)}}
	raw, err := c.partCall(ctx, c.objectPath(item, name, "/parts"), q.Encode(), data)
	if err != nil {
		return 0, err
	}
	var out struct {
		Received int64 `json:"received"`
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return 0, fmt.Errorf("client: the answer to a part: %w", err)
	}
	return out.Received, nil
}

// StartObject starts the upload of an object of size bytes and answers how it is sent: the size of each part and how many there are.
func (c *Client) StartObject(ctx context.Context, item uuid.UUID, name string, fence, size int64) (partSize int64, parts int, err error) {
	body, err := json.Marshal(map[string]int64{"fence": fence, "size": size})
	if err != nil {
		return 0, 0, err
	}
	raw, err := c.call(ctx, http.MethodPut, c.objectPath(item, name, "/start"), "", nil, body)
	if err != nil {
		return 0, 0, err
	}
	var out struct {
		PartSize int64 `json:"part_size"`
		Parts    int   `json:"parts"`
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return 0, 0, fmt.Errorf("client: the answer to a start: %w", err)
	}
	return out.PartSize, out.Parts, nil
}

// UploadObjectPart sends part n (from 1) of the upload Start made. A part sent again with the same bytes is kept once.
func (c *Client) UploadObjectPart(ctx context.Context, item uuid.UUID, name string, fence int64, n int, data []byte) error {
	q := url.Values{"fence": {strconv.FormatInt(fence, 10)}}
	_, err := c.partCall(ctx, c.objectPath(item, name, "/parts/"+strconv.Itoa(n)), q.Encode(), data)
	return err
}

// CommitObject ends the object: size is what the Station sent and sha256 the SHA-256 of all of it, in lower-case hexadecimal, or empty.
// It answers the size the server holds. A commit sent again answers the same.
func (c *Client) CommitObject(ctx context.Context, item uuid.UUID, name string, fence, size int64, sha256hex string) (int64, error) {
	in := map[string]any{"fence": fence, "size": size}
	if sha256hex != "" {
		in["sha256"] = sha256hex
	}
	body, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	raw, err := c.call(ctx, http.MethodPut, c.objectPath(item, name, "/commit"), "", nil, body)
	if err != nil {
		return 0, err
	}
	var out struct {
		Size int64 `json:"size"`
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return 0, fmt.Errorf("client: the answer to a commit: %w", err)
	}
	return out.Size, nil
}

// ModulePart reads a part of a file that a route of a module gives for an item the Station holds under the fence: length bytes from first on
// (at most 16 MiB), or fewer when the file ends before. tail is a path as Module takes it.
func (c *Client) ModulePart(ctx context.Context, tail string, fence, first, length int64) ([]byte, error) {
	if !moduleTail(tail) {
		return nil, ErrModulePath
	}
	if first < 0 || length < 1 || length > maxPart {
		return nil, fmt.Errorf("client: a part is from 1 to %d bytes", int64(maxPart))
	}
	path, query := c.orgPath(tail), url.Values{"fence": {strconv.FormatInt(fence, 10)}}.Encode()
	claims, err := c.claims(http.MethodGet, path, query, nil)
	if err != nil {
		return nil, err
	}
	token, err := stationkey.Sign(c.key, claims)
	if err != nil {
		return nil, err
	}
	part := fmt.Sprintf("bytes=%d-%d", first, first+length-1)
	return c.callWithTokenWithin(ctx, objectCallTimeout, http.MethodGet, path, query, map[string]string{"Range": part}, nil, token)
}
