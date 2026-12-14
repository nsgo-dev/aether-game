package progression

// Versions 70-79 belong to the wave 3 ops and social work: persisted player reports and server settings (the message of the day).
func init() {
	// Player reports filed in game (ReportStore): the payload is the JSON ReportRecord with the reported player's captured chat lines; reporter and created_at are columns so the per-reporter rate limit can be rebuilt after a restart.
	RegisterMigration(70, "player reports",
		`CREATE TABLE IF NOT EXISTS player_reports (
			id BIGINT PRIMARY KEY,
			created_at BIGINT NOT NULL,
			reporter TEXT NOT NULL,
			target TEXT NOT NULL,
			status TEXT NOT NULL,
			payload TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_player_reports_reporter ON player_reports (reporter, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_player_reports_target ON player_reports (target)`,
	)
	// Small operator-edited server settings keyed by name (SettingsStore), such as the message of the day.
	RegisterMigration(71, "server settings",
		`CREATE TABLE IF NOT EXISTS server_settings (
			name TEXT PRIMARY KEY,
			updated_at BIGINT NOT NULL,
			value TEXT NOT NULL
		)`,
	)
}
