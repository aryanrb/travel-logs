-- name: ClaimBudgetAlert :execrows
INSERT INTO budget_alerts (trip_id, scope, level, budget) VALUES (@trip_id, @scope, @level, @budget)
ON CONFLICT DO NOTHING;
