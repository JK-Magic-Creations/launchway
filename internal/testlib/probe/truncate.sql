CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}';
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
GRANT USAGE ON SCHEMA kernel TO lwt_probe_{{.S}};
GRANT TRUNCATE ON kernel.schema_migrations TO lwt_probe_{{.S}};
