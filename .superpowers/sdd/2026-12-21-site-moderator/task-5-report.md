# Task 5 report
Files: internal/auth/active.go (RequireActiveUser(status, allow): banned 401, suspended read-only else 403), internal/services/users.go (errSuspended -> errBanned; Login/Google refuse only banned), internal/routes/v1/main.go (Prefix const, suspendedWrites map, mount), main.go (uses v1.Prefix), internal/services/moderation_test.go (new tests, runRoute helper registers a real route), internal/routes/v1/main_test.go (allowlist keys match registered routes).
Commands: go build ./... ok; go test ./... all ok (red run first: tests failed to compile against old signature).
Deviations: router is Group("/v1"), so keys carry the "/v1" prefix (exported v1.Prefix, also used by main.go so they cannot drift). POST /v1/me/appeal is allowlisted but not yet a route (test skips it).
Self-review: HEAD allowed alongside GET; unknown/deleted user still 401 via Status.
