# Backups, restore and character rollback

The dedicated server (`cmd/server`) takes consistent online backups of its SQLite database (`-save-dir`, or a SQLite `-db`) while players keep playing. PostgreSQL deployments back up with `pg_dump` instead; `-backup-dir` refuses to start on a PostgreSQL store.

## Taking backups

| Flag | Meaning |
| --- | --- |
| `-backup-dir <dir>` | Directory for backup files. Enables `POST /admin/backup`, `GET /admin/backups` and `POST /admin/character/restore`. |
| `-backup-interval <duration>` | Take a scheduled backup this often (`6h`, `30m`). `0` (default) disables the schedule. Needs `-backup-dir`. |
| `-backup-keep <n>` | Keep the newest `n` backups (default 14); older ones are deleted after each new backup. |

Each backup is one self-contained SQLite file named `aether-<UTC time>.db` (for example `aether-20261212T031500.000000000Z.db`). It is written with `VACUUM INTO` into a temporary file and renamed into place, so a crash never leaves a torn backup and an existing file is never overwritten. Before every backup the server writes the queued character saves, so the backup holds every character's latest progress.

Take a backup by hand (the admin API listens on `-metrics`, loopback by default):

```sh
curl -s -X POST -H "Authorization: Bearer $AETHER_ADMIN_TOKEN" -H "X-Admin-Actor: alice" http://127.0.0.1:8081/admin/backup
# {"file":"aether-20261212T031500.000000000Z.db","size":1867776}

curl -s -H "Authorization: Bearer $AETHER_ADMIN_TOKEN" http://127.0.0.1:8081/admin/backups
```

Every backup taken through the API is recorded in the admin audit log (`GET /admin/audit`). Copy backup files off the host (object storage, another machine) on your own schedule; the backup directory alone does not protect against losing the disk.

## Restoring the whole database

Use this after data loss or corruption. Everything written after the backup (characters, accounts, guilds, mail, sanctions) is lost.

1. Stop the server (`SIGTERM`; it writes queued saves and pending sanctions before it exits).
2. Move the current database aside: `aether.db`, `aether.db-wal` and `aether.db-shm` in the save directory. Keep them until the restore is confirmed.
3. Copy the chosen backup into place as `aether.db`. Do not copy any `-wal` or `-shm` file; the backup has none.
4. Start the server with the same flags. It opens the database, applies any schema migrations newer than the backup, and logs the schema version.
5. Check it: `GET /admin/stats` reports `schemaVersion`; `GET /admin/character?name=<name>` shows a known character's level, gold and gear.

A server refuses to open a database whose schema is newer than the binary (`progression: database schema is newer than this binary`), so a backup from a newer release must be restored with that release.

## Rolling back one character

Use this when a single character lost items or gold (a bug, a compromised account) and the rest of the world must stay as it is.

```sh
curl -s -X POST -H "Authorization: Bearer $AETHER_ADMIN_TOKEN" -H "X-Admin-Actor: alice" \
  -d '{"name":"Hero","backup":"aether-20261212T031500.000000000Z.db"}' \
  http://127.0.0.1:8081/admin/character/restore
# {"restored":"Hero","backup":"aether-20261212T031500.000000000Z.db","level":40,"gold":5000}
```

- The character must be offline. Kick it first (`POST /admin/kick {"name":"Hero"}`); an online character answers `409 {"error":"online"}`.
- While the restore runs the character cannot log in, so nothing can be saved on top of it.
- Only that character's save is replaced, in one transaction. Other characters, the account, guild membership, friends and mail are untouched.
- The backup is opened read-only; the backup file is never modified.
- The rollback is recorded in the audit log with the operator, the backup file and the restored level and gold.

## Deleted characters

Deleting a character through the account API (`POST /auth/characters/delete`) requires the character's name echoed back as confirmation. The character is kept for 7 days: the owning account can restore it (`GET /auth/characters` lists it under `deleted`, `POST /auth/characters/restore` brings it back), or an operator can with `POST /admin/character/undelete {"name":"Hero"}`. After 7 days it is purged (hourly and whenever the account's roster is read) and only a backup can bring it back.
