CREATE ROLE lwt_bypass_{{.S}} NOLOGIN BYPASSRLS;
CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}' NOINHERIT;
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
GRANT lwt_bypass_{{.S}} TO lwt_probe_{{.S}} WITH INHERIT FALSE, SET TRUE;
