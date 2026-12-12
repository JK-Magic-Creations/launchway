-- A table of Organizations the application login may not delete from and that is not one of the tables that only grow: the
-- module's widgets lose the right, as a hand-made change to the database could take it. The sweep could never empty them.
REVOKE DELETE ON fixture.widgets FROM lw_app;
