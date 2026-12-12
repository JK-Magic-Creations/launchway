CREATE ROLE lwt_super_{{.S}} NOLOGIN SUPERUSER;
CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}';
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
GRANT lwt_super_{{.S}} TO lwt_probe_{{.S}};
