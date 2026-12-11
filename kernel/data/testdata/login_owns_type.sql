CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}';
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
CREATE TYPE public.lwt_kind_{{.S}} AS ENUM ('a');
ALTER TYPE public.lwt_kind_{{.S}} OWNER TO lwt_probe_{{.S}};
