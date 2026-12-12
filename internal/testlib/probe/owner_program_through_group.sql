CREATE ROLE lwt_group_{{.S}} NOLOGIN;
CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}';
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
GRANT pg_execute_server_program TO lwt_group_{{.S}};
GRANT lwt_group_{{.S}} TO lwt_probe_{{.S}};
