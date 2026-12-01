# Security Policy

## Supported Versions

Only the latest stable version is supported.

## Stored credential migration

Picoflux stores Miniflux API and Fever client keys as SHA-256 digests after the credential migration. New API tokens are returned only when they are created; retained credentials from before the migration continue to work without plaintext remaining in active table rows.

Old database pages, backups, and SQLite WAL or journal files can still contain recoverable plaintext credentials. After migration, follow your backup and retention policy for those files; use a checkpointed, vacuumed copy where secure erasure is required, and rotate API or Fever credentials if any old copy may have been exposed. Moving or rebuilding the live database does not revoke a credential copied from an older backup.

## Category names before an upgrade

The upgrade enforces case-insensitive category names within each account. Before upgrading, back up the database and check for collisions with a read-only query:

```sql
SELECT user_id, lower(title) AS name, group_concat(id) AS category_ids
FROM categories
GROUP BY user_id, lower(title)
HAVING count(*) > 1;
```

Rename colliding categories in the running version before upgrading. Keep their IDs so feeds stay in their assigned categories. If the upgrade stops on a collision, that migration does not rename or delete anything; reconcile the names before retrying. Keep the pre-upgrade backup for rollback instead of running an older binary against the migrated database.

## Reporting a Vulnerability

Preferably, [report the vulnerability privately using GitHub](https://github.com/miniflux/v2/security/advisories/new) ([documentation](https://docs.github.com/en/code-security/security-advisories/guidance-on-reporting-and-writing/privately-reporting-a-security-vulnerability)).

If you do not want to use GitHub, send an email to `security AT miniflux DOT net` with all the steps to reproduce the problem.
