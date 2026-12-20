package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

const (
	// maxUpload is the most a file sent with --in may hold: the class of the operations that take bytes allows 16 MiB in one request.
	maxUpload = 16 << 20
	// maxDownload is the most one command writes to a file; a longer file is read in ranges (--range).
	maxDownload = 64 << 30
)

// checkFiles refuses what a command that takes or gives a file is not given, or is given and cannot use: --in for a command that takes a
// file and --out for one that gives a file, each once, and neither for any other command. Nothing has been sent.
func (r *runner) checkFiles(cmd faces.Command, g globals) int {
	switch {
	case cmd.FileIn && g.in == "":
		r.log.Error("this command takes a file: give it with --in FILE")
	case !cmd.FileIn && g.in != "":
		r.log.Error("--in is for a command that takes a file: this command does not")
	case cmd.FileOut && g.out == "":
		r.log.Error("this command gives a file: say where to write it with --out FILE, or - for standard output")
	case !cmd.FileOut && g.out != "":
		r.log.Error("--out is for a command that gives a file: this command does not")
	default:
		return exitOK
	}
	return exitUsage
}

// upload sends the file --in names as the body of a command of bytes: the file is read whole (at most maxUpload), its SHA-256 goes in the
// header the server checks it against, and the answer is printed as any other.
func (r *runner) upload(ctx context.Context, s *session, cmd faces.Command, req faces.Request, g globals, format string) int {
	data, err := readFile(g.in, maxUpload)
	if err != nil {
		r.log.Error("the file cannot be read", slog.Any("error", err))
		return exitUsage
	}
	sum := sha256.Sum256(data)
	req.Header.Set(contract.BytesHeader, hex.EncodeToString(sum[:]))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Body = data
	res, err := s.conn.send(ctx, req)
	if err != nil {
		r.log.Error("the request failed", slog.Any("error", err))
		return exitFailure
	}
	if res.status < 200 || res.status > 299 {
		return r.refusal(res)
	}
	return r.print(cmd, res, format, g.columns)
}

// readFile reads a file of at most limit bytes: a longer one is refused without being read to the end.
func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("the file is larger than %d bytes", limit)
	}
	return data, nil
}

// download writes the file a command gives to the place --out names: a new file (one that exists is not overwritten), or standard output
// for "-". A file that was begun and not finished is removed, so a short file is never taken for the whole of one. The answer's
// Content-Range, when it is a part, is said on standard error.
func (r *runner) download(ctx context.Context, s *session, req faces.Request, g globals) int {
	var out io.Writer = r.env.Stdout
	var file *os.File
	if g.out != "-" {
		f, err := os.OpenFile(g.out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			r.log.Error("the file cannot be made (it must not exist)", slog.Any("error", err))
			return exitUsage
		}
		file, out = f, f
	}
	res, err := s.conn.download(ctx, req, out)
	if file != nil {
		err = errors.Join(err, file.Close())
		if err != nil || res.status < 200 || res.status > 299 {
			err = errors.Join(err, os.Remove(g.out))
		}
	}
	switch {
	case err != nil && errors.Is(err, ErrUnreachable):
		r.log.Error("the request failed", slog.Any("error", err))
		return exitFailure
	case err != nil:
		r.log.Error("the file was not written", slog.Any("error", err))
		return exitFailure
	case res.status < 200 || res.status > 299:
		return r.refusal(res)
	}
	if cr := res.header.Get("Content-Range"); cr != "" {
		r.log.Info("a part of the file was written", slog.String("range", cr))
	}
	return exitOK
}

// download makes the request and writes the body of a 2xx answer to w as it arrives, at most maxDownload bytes; any other answer is read
// whole (at most maxAnswer) into the answer's body, as send does, so it can be reported.
func (c *conn) download(ctx context.Context, req faces.Request, w io.Writer) (ans answer, err error) {
	target, err := c.address(req)
	if err != nil {
		return answer{}, err
	}
	hr, err := http.NewRequestWithContext(ctx, req.Method, target, nil)
	if err != nil {
		return answer{}, fmt.Errorf("cli: %w", err)
	}
	for k, v := range req.Header {
		hr.Header[k] = v
	}
	hr.Header.Set("User-Agent", "launchway-cli/"+c.version)
	if c.token != "" {
		hr.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.debug != nil {
		c.debug.Info("request", slog.String("method", req.Method), slog.String("url", target), slog.Any("headers", hr.Header))
	}
	res, err := c.client.Do(ctx, hr)
	if err != nil {
		return answer{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	ans = answer{status: res.StatusCode, header: res.Header}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		ans.body, err = readAll(res.Body, maxAnswer)
		if err != nil {
			return ans, fmt.Errorf("%w: %w", ErrUnreachable, err)
		}
		return ans, nil
	}
	n, err := io.Copy(w, io.LimitReader(res.Body, maxDownload+1))
	switch {
	case err != nil:
		return ans, fmt.Errorf("%w: %w", ErrUnreachable, err)
	case n > maxDownload:
		return ans, ErrTooBig
	case res.ContentLength >= 0 && n != res.ContentLength:
		return ans, fmt.Errorf("%w: the answer ended after %d of %d bytes", ErrUnreachable, n, res.ContentLength)
	}
	if c.debug != nil {
		c.debug.Info("answer", slog.Int("status", res.StatusCode), slog.String("request_id", res.Header.Get("X-Request-Id")), slog.Int64("bytes", n))
	}
	return ans, nil
}
