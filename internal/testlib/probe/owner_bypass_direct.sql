CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}' BYPASSRLS;
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
