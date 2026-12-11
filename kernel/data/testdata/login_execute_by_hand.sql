CREATE ROLE lwt_probe_{{.S}} LOGIN PASSWORD 'lwt_probe_{{.S}}';
GRANT CONNECT ON DATABASE {{.DB}} TO lwt_probe_{{.S}};
CREATE FUNCTION public.lwt_f_{{.S}}() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
REVOKE ALL ON FUNCTION public.lwt_f_{{.S}}() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.lwt_f_{{.S}}() TO lwt_probe_{{.S}};
