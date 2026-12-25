# Export files

Reference for the file a person downloads from account security, and how it is imported. An export is one person's content. To move or protect a whole server, use a [backup](backup-and-recovery.md).

## What is in it

`GET /api/export` returns a ZIP in the current format, `cookbook-export-v11`. It holds the account's own recipes with photos (not trashed ones), cookbooks, courses with lessons, menus, bookmarks and credits.

`POST /api/import` creates **new, private** copies owned by the importing account. Version history isn't carried over.

- **Links between items survive only inside the file.** If a lesson or menu points to a recipe that isn't exported, the entry stays but its link is dropped and counted in the result.
- **Credits become unverified claims.** They are never attached to a profile on the new server. Someone else's private profile is left out.
- **Bookmarks stay bookmarks.** They give no access, and don't attach themselves to imported copies.
- **Saved snapshots** of recipes from other servers are imported as plain bookmarks unless the person ticks the option to keep the content, which sends `X-Cookbook-Preserve-Personal-Snapshots: true`. Kept content is marked as unverified. A snapshot an administrator has restricted or removed stops the export.

## Limits

The file can be at most 100 MB, with 50 photos totalling 50 MB, 10,000 recipes, 1,000 cookbooks, 1,000 courses and 1,000 menus.

## Versions

Every older version can still be imported. A new exported field needs a new version, because older servers reject fields they don't know.

| Version | Added |
|---|---|
| v1 | Recipes and cookbooks, as JSON |
| v2 | ZIP file with photos |
| v3 | Recipe bookmarks |
| v4 | Credits |
| v5 | Cookbook bookmarks |
| v6 | Course bookmarks |
| v7 | Courses and lessons |
| v8 | Snapshots of recipes from other servers |
| v9 | Course credits |
| v10 | Menus |
| v11 | Minutes and hands-off marks on steps |
