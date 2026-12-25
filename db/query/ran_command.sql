-- name: StartRanCommand :execrows
-- 1 when this till never started the command, 0 when it already did.
INSERT INTO ran_commands (central_url, command_id) VALUES (?, ?)
ON CONFLICT (central_url, command_id) DO NOTHING;

-- name: GetRanCommand :one
SELECT outcome, error FROM ran_commands WHERE central_url = ? AND command_id = ?;

-- name: FinishRanCommand :exec
UPDATE ran_commands SET outcome = ?, error = ? WHERE central_url = ? AND command_id = ?;
