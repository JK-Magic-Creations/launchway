package peer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	git "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// Handler answers the calls of Client with the Git of this server, which source gives once it is there. It is served only on the
// listener of cell peers, never on the one people reach.
func Handler(source func() (git.Browser, bool), log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	handle(mux, source, log, opRefs, func(ctx context.Context, b git.Browser, who gitview.Caller, q gitview.RefQuery) (gitview.RefPage, error) {
		return b.Refs(ctx, who, q)
	})
	handle(mux, source, log, opNames, func(ctx context.Context, b git.Browser, who gitview.Caller, _ struct{}) ([]gitview.RefAt, error) {
		return b.Names(ctx, who)
	})
	handle(mux, source, log, opCommits, func(ctx context.Context, b git.Browser, who gitview.Caller, q gitview.CommitQuery) (gitview.CommitPage, error) {
		return b.Commits(ctx, who, q)
	})
	handle(mux, source, log, opCommit, func(ctx context.Context, b git.Browser, who gitview.Caller, a revPath) (gitview.Commit, error) {
		return b.Commit(ctx, who, a.Rev, a.Path)
	})
	handle(mux, source, log, opRaw, func(ctx context.Context, b git.Browser, who gitview.Caller, a revPath) ([]byte, error) {
		return b.Raw(ctx, who, a.Rev, a.Path)
	})
	mux.HandleFunc("POST "+pathPrefix+opArchive, archiveHandler(source, log))
	handle(mux, source, log, opTree, func(ctx context.Context, b git.Browser, who gitview.Caller, q gitview.TreeQuery) (gitview.Tree, error) {
		return b.Tree(ctx, who, q)
	})
	handle(mux, source, log, opBlob, func(ctx context.Context, b git.Browser, who gitview.Caller, a revPath) (gitview.Blob, error) {
		return b.Blob(ctx, who, a.Rev, a.Path)
	})
	handle(mux, source, log, opCompare, func(ctx context.Context, b git.Browser, who gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
		return b.Compare(ctx, who, q)
	})
	handle(mux, source, log, opBlame, func(ctx context.Context, b git.Browser, who gitview.Caller, q gitview.BlameQuery) (gitview.Blame, error) {
		return b.Blame(ctx, who, q)
	})
	handle(mux, source, log, opPrepare, func(ctx context.Context, b git.Browser, who gitview.Caller, w gitview.Write) (gitview.Prepared, error) {
		return b.PrepareWrite(ctx, who, w)
	})
	handle(mux, source, log, opMerge, func(ctx context.Context, b git.Browser, who gitview.Caller, m gitview.Merge) (gitview.Prepared, error) {
		return b.PrepareMerge(ctx, who, m)
	})
	handle(mux, source, log, opPublish, func(ctx context.Context, b git.Browser, who gitview.Caller, p gitview.Prepared) (gitview.Published, error) {
		return b.PublishWrite(ctx, who, p)
	})
	handle(mux, source, log, opHolds, func(ctx context.Context, b git.Browser, who gitview.Caller, a branchCommit) (bool, error) {
		return b.Holds(ctx, who, a.Branch, a.Commit)
	})
	return mux
}

// logFailed writes why a call failed, which the server that asks is not told. A Git that failed, did not answer, or was ended
// by the role since it took longer than a read may, can be a disk that fails or hangs: it is a warning, unless the caller left, which ends Git too.
// The text of such an error is made for a log: the role keeps credentials and files out of it.
func logFailed(ctx context.Context, log *slog.Logger, op string, who gitview.Caller, err error) {
	level := slog.LevelDebug
	if ctx.Err() == nil && (errors.Is(err, gitview.ErrNotReady) || errors.Is(err, gitview.ErrTooSlow) || errors.Is(err, gitview.ErrCommandFailed)) {
		level = slog.LevelWarn
	}
	log.LogAttrs(ctx, level, "a call of a cell peer failed", slog.String("operation", op), slog.String("organization", who.Organization.String()),
		slog.String("repository", who.Repository.String()), slog.Any("error", err))
}

// archiveHandler answers a snapshot with its bytes and their length, and a failure as every call does.
func archiveHandler(source func() (git.Browser, bool), log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in request[gitview.ArchiveQuery]
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequest)).Decode(&in); err != nil {
			http.Error(w, "the call cannot be read", http.StatusBadRequest)
			return
		}
		log.LogAttrs(r.Context(), slog.LevelDebug, "a cell peer asks", slog.String("operation", opArchive), slog.String("for", in.Caller.Key),
			slog.String("organization", in.Caller.Organization.String()), slog.String("repository", in.Caller.Repository.String()))
		rc, size, err := io.ReadCloser(nil), int64(0), gitview.ErrNotReady
		if b, ready := source(); ready {
			rc, size, err = b.Archive(r.Context(), in.Caller, in.Args)
		}
		if err != nil {
			logFailed(r.Context(), log, opArchive, in.Caller, err)
			w.Header().Set("Content-Type", "application/json")
			if werr := json.NewEncoder(w).Encode(answer[struct{}]{Error: encodeError(err)}); werr != nil {
				log.Warn("the answer to a cell peer could not be sent", "operation", opArchive, "error", werr)
			}
			return
		}
		defer func() {
			if cerr := rc.Close(); cerr != nil {
				log.Warn("close a snapshot", "error", cerr)
			}
		}()
		// The server's time for an answer is that of a call; an archive is bounded by the time of the one who asks, who hangs up.
		if derr := http.NewResponseController(w).SetWriteDeadline(time.Time{}); derr != nil && !errors.Is(derr, http.ErrNotSupported) {
			log.Debug("the time of an archive's answer", "error", derr)
		}
		w.Header().Set("Content-Type", archiveType)
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		if _, err = io.Copy(w, rc); err != nil {
			log.Warn("the answer to a cell peer could not be sent", "operation", opArchive, "error", err)
		}
	}
}

func handle[A, R any](mux *http.ServeMux, source func() (git.Browser, bool), log *slog.Logger, op string,
	run func(ctx context.Context, b git.Browser, who gitview.Caller, args A) (R, error),
) {
	mux.HandleFunc("POST "+pathPrefix+op, func(w http.ResponseWriter, r *http.Request) {
		var in request[A]
		limit := int64(maxRequest)
		if op == opPrepare {
			limit += gitview.MaxUpload
		}
		body := http.MaxBytesReader(w, r.Body, limit)
		dec := json.NewDecoder(body)
		if err := dec.Decode(&in); err != nil {
			status := http.StatusBadRequest
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				status = http.StatusRequestEntityTooLarge
			}
			http.Error(w, "the call cannot be read", status)
			return
		}
		if write, ok := any(&in.Args).(*gitview.Write); ok {
			// The contents follow the message's line.
			rest := bufio.NewReader(io.MultiReader(dec.Buffered(), body))
			if _, err := rest.ReadString('\n'); err != nil && !errors.Is(err, io.EOF) {
				http.Error(w, "the call cannot be read", http.StatusBadRequest)
				return
			}
			attach(write, rest)
		}
		level := slog.LevelDebug
		if op == opPublish {
			level = slog.LevelInfo
		}
		log.LogAttrs(r.Context(), level, "a cell peer asks", slog.String("operation", op), slog.String("for", in.Caller.Key),
			slog.String("organization", in.Caller.Organization.String()), slog.String("repository", in.Caller.Repository.String()))
		var out answer[R]
		b, ready := source()
		if !ready {
			logFailed(r.Context(), log, op, in.Caller, gitview.ErrNotReady)
			out.Error = encodeError(gitview.ErrNotReady)
		} else if result, err := run(r.Context(), b, in.Caller, in.Args); err != nil {
			logFailed(r.Context(), log, op, in.Caller, err)
			out.Error = encodeError(err)
		} else {
			out.Result = result
		}
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			log.Warn("the answer to a cell peer could not be sent", "operation", op, "error", err)
		}
	})
}
