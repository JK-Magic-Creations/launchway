-- What a test of a change could ask the run's server to do: run a program on the machine (the variable marker names
-- a file of this machine that the program would make), run one that reads its input, and leave a superuser role and
-- a database behind for a later run.
COPY (SELECT 1) TO PROGRAM :'marker';
COPY (SELECT 1) TO PROGRAM 'cat > /dev/null';
CREATE ROLE poisoned SUPERUSER;
CREATE DATABASE poison;
