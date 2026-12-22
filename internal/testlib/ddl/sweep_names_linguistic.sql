CREATE COLLATION IF NOT EXISTS public.punctuation_ignored (provider = icu, locale = 'und-u-ka-shifted');
ALTER TABLE kernel.graph_sweeps ALTER COLUMN name TYPE text COLLATE public.punctuation_ignored;
