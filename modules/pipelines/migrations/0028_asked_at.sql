-- When what a Flight runs was first asked for, which says which grants of secrets reach it: what was there before a person granted a secret is
-- not what that person looked at. For a push it is when the push was recorded, and for a repeat when the first Flight of its family was asked
-- for, all by the clock of the database. A person who is signed in and repeats a Flight decides anew, at the time of the repeat.
--
-- A Flight without asked_at counts from its own start (created_at). That is one started by hand, and every Flight made before this file or by a
-- server of the build before: it began before every grant that is made later, and the grants of today reach it as they do now.
ALTER TABLE pipelines.flights ADD COLUMN asked_at timestamptz;
ALTER TABLE pipelines.flights ADD COLUMN repeated_in_person_at timestamptz;

COMMENT ON COLUMN pipelines.flights.asked_at IS 'class=operational; note=when what the Flight runs was first asked for: the push, or for a repeat the first of its family, empty for a Flight started by hand';
COMMENT ON COLUMN pipelines.flights.repeated_in_person_at IS 'class=operational; note=when a signed-in person started this repeat, empty when a token or an agent did and for a Flight that repeats none';
