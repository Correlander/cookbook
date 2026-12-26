# Export files

Reference for the file a person downloads from account security, and how it is imported. An export is one person's content. To move or protect a whole server, use a [backup](backup-and-recovery.md).

## What is in it

`GET /api/export` returns a ZIP. It holds the account's own recipes with photos (not trashed ones), cookbooks, courses with lessons, menus, bookmarks and credits.

`POST /api/import` creates **new, private** copies owned by the importing account. Version history isn't carried over.

- **Links between items survive only inside the file.** If a lesson or menu points to a recipe that isn't exported, the entry stays but its link is dropped and counted in the result.
- **Credits become unverified claims.** They are never attached to a profile on the new server. Someone else's private profile is left out.
- **Bookmarks stay bookmarks.** They give no access, and don't attach themselves to imported copies.

## Limits

The file can be at most 2 GB, counting photos, and everything except photos can be at most 100 MB. It can hold up to 10,000 recipes, 1,000 cookbooks, 1,000 courses and 1,000 menus.
