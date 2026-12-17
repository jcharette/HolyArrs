-- Look up unsure download categories by downloader and lower-case key
-- without scanning every item of that downloader.
CREATE INDEX dl_items_downloader_lower_key ON dl_items(downloader_id, lower(key));
CREATE INDEX dl_match_queue_downloader_lower_key ON dl_match_queue(downloader_id, lower(key));
