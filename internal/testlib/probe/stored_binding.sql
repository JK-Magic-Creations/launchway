CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}';
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
ALTER ROLE lwt_probe_{{.S}} SET launchway.org = '00000000-0000-0000-0000-000000000001';
