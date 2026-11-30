CREATE TABLE run_result_summaries (
    run_id TEXT NOT NULL,
    target_id TEXT NOT NULL,
    target_name TEXT NOT NULL,
    insecure_http INTEGER NOT NULL,
    insecure_tls INTEGER NOT NULL,
    transport_warning TEXT NOT NULL,
    result_summary TEXT,
    PRIMARY KEY (run_id, target_id),
    FOREIGN KEY (run_id, target_id) REFERENCES run_targets(run_id, target_id) ON DELETE CASCADE
) WITHOUT ROWID;

CREATE VIEW run_result_summary_source AS
SELECT run_id, target_id,
       COALESCE(json_extract(target_json, '$.name'), '') AS target_name,
       COALESCE(json_extract(target_json, '$.transport.allowInsecureHTTP'), 0) AS insecure_http,
       COALESCE(json_extract(target_json, '$.transport.allowInsecureTLS'), 0) AS insecure_tls,
       COALESCE(json_extract(target_json, '$.configuration.transportWarning'), '') AS transport_warning,
       CASE WHEN result_json IS NOT NULL THEN json_object(
               'runID', json_extract(result_json, '$.runID'),
               'targetID', json_extract(result_json, '$.targetID'),
               'checkerKey', json_extract(result_json, '$.checkerKey'),
               'status', json_extract(result_json, '$.status'),
               'startedAt', json_extract(result_json, '$.startedAt'),
               'completedAt', json_extract(result_json, '$.completedAt'),
               'durationMillis', json_extract(result_json, '$.durationMillis'),
               'summary', json_extract(result_json, '$.summary'),
               'partial', json(CASE WHEN json_extract(result_json, '$.partial') THEN 'true' ELSE 'false' END),
               'findings', CASE WHEN json_type(result_json, '$.findings[0]') IS NOT NULL THEN json_array(
                   json_object('title', json_extract(result_json, '$.findings[0].title'),
                               'detail', json_extract(result_json, '$.findings[0].detail'))
               ) END
       ) END AS result_summary
FROM run_targets;

INSERT INTO run_result_summaries SELECT * FROM run_result_summary_source;

CREATE TRIGGER run_result_summaries_insert AFTER INSERT ON run_targets
BEGIN
    INSERT INTO run_result_summaries
    SELECT * FROM run_result_summary_source WHERE run_id = NEW.run_id AND target_id = NEW.target_id;
END;

CREATE TRIGGER run_result_summaries_update AFTER UPDATE OF target_json, result_json ON run_targets
BEGIN
    INSERT OR REPLACE INTO run_result_summaries
    SELECT * FROM run_result_summary_source WHERE run_id = NEW.run_id AND target_id = NEW.target_id;
END;
