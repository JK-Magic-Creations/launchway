-- name: A :many
SELECT x.b FROM probe.t AS x(a, b, c, d) JOIN probe.t y ON y.id = x.b WHERE x.a = @org_id ORDER BY x.d;
