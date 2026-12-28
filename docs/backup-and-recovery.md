# Backup and recovery

A backup is one archive of the whole server: database and photos. It is different from a personal [export](export-format.md), which holds one person's recipes and can't restore a server.

**The archive isn't encrypted.** It contains everyone's private recipes and account data. The scripts make it readable only by you. Keep it somewhere private, and encrypt it before it leaves the machine.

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

This checks the archive, stops Cookbook, and **replaces** the current database and photos. It doesn't back up what it replaces, so make a backup first if you might want it. Then it checks the copied files, and starts Cookbook again if it was running.

Restoring also brings back private links to recipes that were stopped after the backup was made. Turn off private links in instance settings if that matters.

If something fails after the replacement has started, Cookbook stays stopped so you can look.

Practice a restore on a spare machine before you need one.

## Requirements

- Python 3.9 or newer, and Podman or Docker with Compose. Set `COOKBOOK_COMPOSE_ENGINE` to `podman` or `docker` to choose, and `COOKBOOK_BACKUP_DIR` to change the default folder.

## What the check proves

The archive lists a fingerprint of every file. Both scripts check that nothing is damaged, missing or unexpected, and that the database can be read. A backup that fails is deleted, and a restore that fails this check changes nothing. It **doesn't** prove that nobody tampered with the archive, because someone who can change the files can change the list too.

A backup opens only in a version of Cookbook with the same database layout. Until there is a release, that layout can change without an upgrade path.
