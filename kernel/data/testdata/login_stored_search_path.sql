CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}';
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
ALTER ROLE lwt_probe_{{.S}} SET search_path = pg_catalog;
