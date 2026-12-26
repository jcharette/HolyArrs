-- The name of the small hidden file HolyArrs put in a Library folder, so it can
-- tell that folder from the empty one under a drive that is not mounted.
-- Empty: none was put there, and nothing is asked of the folder.
ALTER TABLE library_folders ADD COLUMN marker TEXT NOT NULL DEFAULT '';
