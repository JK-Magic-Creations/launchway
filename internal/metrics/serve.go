package metrics

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
)

// ContentType is the media type of the text exposition format.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// Handler serves the registry at /metrics. A non-empty token is required as
// "Authorization: Bearer <token>"; the comparison takes the same time whatever
// the guess. Nothing else is served: every other path answers 404, so a
// request meant for the product's own address finds nothing here.
func Handler(r *Registry, token string) http.Handler { return HandlerWith(r, token) }

// Mount is another handler served on the metrics listener, at a path or a path prefix ("/debug/pprof/").
// The handler does its own access check: Handler's token rule covers /metrics only.
type Mount struct {
	Pattern string
	Handler http.Handler
}

// HandlerWith is Handler plus the mounts.
func HandlerWith(r *Registry, token string, mounts ...Mount) http.Handler {
	mux := http.NewServeMux()
	for _, m := range mounts {
		mux.Handle(m.Pattern, m.Handler)
	}
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, req *http.Request) {
		if token != "" {
			got := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
			if !strings.HasPrefix(req.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Content-Type", ContentType)
		w.Header().Set("Cache-Control", "no-store")
		_ = r.Write(w)
	})
	return mux
}

// Serve listens on addr and serves the registry until ctx ends. It returns
// the bound address (useful when addr names port 0) as soon as it listens.
func Serve(ctx context.Context, r *Registry, addr, token string) (string, error) {
	return ServeWith(ctx, r, addr, token)
}

// ServeWith is Serve with extra handlers mounted on the same listener. A mount that needs longer than the
// listener's write timeout extends its own deadline with http.ResponseController.
func ServeWith(ctx context.Context, r *Registry, addr, token string, mounts ...Mount) (string, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	srv := &http.Server{Handler: HandlerWith(r, token, mounts...), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = err // a failed metrics listener never stops the product
		}
	}()
	return ln.Addr().String(), nil
}
