-- Covering index on files arrival time, state and role, so Home's Just
-- arrived reads newest present main files without touching the files table
-- or changing plans for queries that filter only by state and role.
CREATE INDEX files_added_at ON files(added_at DESC, state, role);
