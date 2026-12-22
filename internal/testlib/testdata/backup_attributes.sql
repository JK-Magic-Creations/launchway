SELECT rolsuper, rolbypassrls, rolcreaterole OR rolcreatedb OR rolreplication FROM pg_roles WHERE rolname = current_user
