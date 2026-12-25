package main

import "context"

// Followed cookbooks belong to the whole site, not to one account. Times are
// Unix seconds. The recipe is kept as the JSON its own site sent, after checks,
// because nothing here edits it or searches inside it.
const followedCookbooksDDL = `CREATE TABLE followed_cookbooks (
	id TEXT PRIMARY KEY,
	origin TEXT NOT NULL,
	cookbook_id TEXT NOT NULL,
	site_name TEXT NOT NULL,
	title TEXT NOT NULL,
	description TEXT NOT NULL,
	offered_recipe_count INTEGER NOT NULL,
	state TEXT NOT NULL CHECK(state IN ('ok','unreachable','withdrawn')),
	etag TEXT NOT NULL,
	followed_at INTEGER NOT NULL,
	last_checked_at INTEGER NOT NULL,
	last_read_at INTEGER NOT NULL,
	UNIQUE(origin,cookbook_id)
);
CREATE TABLE followed_recipes (
	follow_id TEXT NOT NULL REFERENCES followed_cookbooks(id) ON DELETE CASCADE,
	recipe_id TEXT NOT NULL,
	position INTEGER NOT NULL,
	recipe_json TEXT NOT NULL,
	first_seen_at INTEGER NOT NULL,
	changed_at INTEGER NOT NULL,
	PRIMARY KEY(follow_id,recipe_id)
);`

func applyFollowedCookbooksMigration(ctx context.Context, exec migrationExecutor) error {
	_, err := exec.ExecContext(ctx, followedCookbooksDDL)
	return err
}
