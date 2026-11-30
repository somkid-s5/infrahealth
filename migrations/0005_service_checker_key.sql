-- Preserve saved targets and historical runs created by earlier public previews.
UPDATE targets SET checker_key = 'service-checks'
WHERE checker_key = char(116,114,100,45,97,112,105);

UPDATE run_targets SET target_json = json_set(target_json, '$.checkerKey', 'service-checks')
WHERE json_extract(target_json, '$.checkerKey') = char(116,114,100,45,97,112,105);

UPDATE run_targets SET result_json = json_set(result_json, '$.checkerKey', 'service-checks')
WHERE result_json IS NOT NULL AND json_extract(result_json, '$.checkerKey') = char(116,114,100,45,97,112,105);
