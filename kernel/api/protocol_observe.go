package api

import (
	"log/slog"
	"net/http"
	"time"
)

// ProtocolMetrics receives one observation per request of a protocol door, as the JSON API's Metrics does: the operation is
// "protocol.<module>.<route>" (the route is empty for a request that matched none), and the bytes are those of the answer. It must not
// block. The API's Metrics satisfies it.
type ProtocolMetrics interface {
	ObserveRequest(obs RequestObservation)
}

// observed is the writer the door answers through, which counts what was answered. It is the door's own: a handler is given the guard,
// never this, so Unwrap is the door's alone (the guard sets deadlines through it).
type observed struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (o *observed) WriteHeader(status int) {
	if o.status == 0 {
		o.status = status
	}
	o.ResponseWriter.WriteHeader(status)
}

func (o *observed) Write(p []byte) (int, error) {
	if o.status == 0 {
		o.status = http.StatusOK
	}
	n, err := o.ResponseWriter.Write(p)
	o.bytes += int64(n)
	return n, err
}

func (o *observed) Unwrap() http.ResponseWriter { return o.ResponseWriter }

// observe logs and counts a request that has been answered: the route, the method, the status, the bytes, the time and the request id,
// never a credential, an address or a query.
func (d *protocolDoor) observe(r *http.Request, rq request, out *observed, began time.Time) {
	elapsed := d.cfg.Clock.Since(began)
	status := out.status
	if status == 0 {
		status = http.StatusOK
	}
	route := ""
	if rq.route != nil {
		route = rq.route.Name
	}
	level := slog.LevelInfo
	if status >= 500 {
		level = slog.LevelError
	}
	d.cfg.Logger.LogAttrs(r.Context(), level, "protocol request",
		slog.String("request_id", rq.id), slog.String("route", route), slog.String("method", r.Method),
		slog.Int("status", status), slog.Int64("bytes", out.bytes), slog.Duration("duration", elapsed))
	if d.cfg.Metrics != nil {
		d.cfg.Metrics.ObserveRequest(RequestObservation{OperationID: "protocol." + d.cfg.Module + "." + route, Method: r.Method, Status: status, Duration: elapsed, ResponseBytes: int(min(out.bytes, int64(1<<31-1)))})
	}
}
