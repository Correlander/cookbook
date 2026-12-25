# Backup and recovery

A backup is one archive of the whole server: database, photos and federation keys. It is different from a personal [export](export-format.md), which holds one person's recipes and can't restore a server.

**The archive isn't encrypted.** It contains everyone's private recipes, account data and the server's signing keys. The scripts make it readable only by you. Keep it somewhere private, and encrypt it before it leaves the machine.

## Back up

```sh
./scripts/backup-compose.sh                    # writes to ./backups
./scripts/backup-compose.sh /path/to/private   # or somewhere else
```

This stops Cookbook, copies everything, and starts it again if it was running. The folder must be accessible only by you (`chmod 700`), and either `./backups` or outside the repository.

## Restore

```sh
./scripts/restore-compose.sh /path/to/cookbook-….tar.gz
```

This checks the archive, stops Cookbook, and **replaces** the current database, photos and keys. It doesn't back up what it replaces, so make a backup first if you might want it. Then it checks the result, and starts Cookbook again if it was running.

If something fails after the replacement has started, Cookbook stays stopped so you can look. Older databases are upgraded when the server starts.

Practice a restore on a spare machine before you need one.

## Requirements

- Python 3.9 or newer, and Podman or Docker with Compose. Set `COOKBOOK_COMPOSE_ENGINE` to `podman` or `docker` to choose, and `COOKBOOK_BACKUP_DIR` to change the default folder.
- The Cookbook image must already be built. The scripts use it to check the database and never download one.
- Rootless Docker and Docker with `userns-remap` aren't supported, because the checker can't read the private files there.

## What the check proves

The archive has a manifest with a fingerprint of every file. This catches damage, missing files, and a database paired with the wrong keys. It **doesn't** prove that nobody tampered with the archive, because someone who can change the files can change the manifest too.

## Older archives

| Archive | Restores? |
|---|---|
| Version 3 (current) | Yes |
| Version 2, before actor records were included | Yes, if the database has no Person actors |
| Older, with no keys inside | Only with `--accept-federation-key-loss`. Recipes and photos return, but the server gets a new federation key and other servers must approve it again |

## Checking a database by hand

`describe` lists the Person actors in a database file and `verify` compares a database with such a list. Neither changes anything. Keep any `-wal` file beside the database.

```sh
cookbook-backend instance recovery describe --database cookbook.db > actors.json
cookbook-backend instance recovery verify --database cookbook.db --manifest actors.json
```
