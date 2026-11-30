-- compat: additive
-- existing: events
-- class: events grows
-- want: large-index-not-concurrent
CREATE INDEX events_at ON public.events(at);
