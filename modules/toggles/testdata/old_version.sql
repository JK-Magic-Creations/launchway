-- A version as an earlier build accepted it: a number of a pre-release with a leading zero.
UPDATE toggles.states SET body = replace(body::text, '1.0.0-1', '1.0.0-01')::jsonb;
