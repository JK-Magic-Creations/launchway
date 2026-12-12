CREATE ROLE lwt_repl_{{.S}} NOLOGIN REPLICATION;
CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}';
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
GRANT lwt_repl_{{.S}} TO lwt_probe_{{.S}};
