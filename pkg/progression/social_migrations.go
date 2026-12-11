package progression

// Versions 40-49 belong to the w2-social schema work.
func init() {
	// The character name uniqueness index by confusable skeleton (NameKeyStore): a new character whose name only differs from an existing one by case or look-alike characters is refused.
	RegisterMigration(40, "character name keys",
		`CREATE TABLE IF NOT EXISTS character_name_keys (
			name_key TEXT PRIMARY KEY,
			char_name TEXT NOT NULL,
			created_at BIGINT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_character_name_keys_char ON character_name_keys (char_name)`,
	)
}
