package cli

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The waiting of a command whose answer says what it made is not there yet (x-launchway-wait).
const (
	// awaitTime is the longest a command waits, and awaitEvery how often it reads again.
	awaitTime  = 30 * time.Second
	awaitEvery = 500 * time.Millisecond
)

// await reads what the command made until it is no longer waited for, for at most awaitTime, and returns the last answer read, with
// the status of the first. What cannot be read again is answered as it was given.
func (r *runner) await(ctx context.Context, s *session, cmd faces.Command, res answer) answer {
	location := res.header.Get("Location")
	if cmd.Wait == nil || location == "" || !waiting(cmd, res.body) {
		return res
	}
	r.log.Info("waiting for it to be ready, up to "+awaitTime.String()+"; --no-wait does not wait", slog.String(cmd.Wait.Field, cmd.Wait.While))
	within, stop := context.WithTimeout(ctx, awaitTime)
	defer stop()
	err := wait.Every(within, awaitEvery, func(ctx context.Context) {
		read, err := s.conn.send(ctx, faces.Request{Method: http.MethodGet, Path: location, Header: http.Header{}})
		if err != nil || read.status != http.StatusOK {
			return
		}
		res.body = read.body
		if !waiting(cmd, read.body) {
			stop()
		}
	})
	// The wait always ends with an error. When it is the caller who left, there is nobody to tell that it is not ready.
	if err != nil && ctx.Err() != nil {
		return res
	}
	if waiting(cmd, res.body) {
		r.log.Warn("it is still not ready; read it again in a moment", slog.String(cmd.Wait.Field, cmd.Wait.While))
	}
	return res
}

// waiting says the answer's field still has the value the command waits out.
func waiting(cmd faces.Command, body []byte) bool {
	var fields map[string]any
	return json.Unmarshal(body, &fields) == nil && fields[cmd.Wait.Field] == cmd.Wait.While
}
