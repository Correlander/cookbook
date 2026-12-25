# Working on Cookbook

Self-hosted recipe app: a Go API with SQLite, and a static Astro site with React islands. Read [docs/how-it-works.md](docs/how-it-works.md) first for vocabulary and the save and share flows. [docs/architecture.md](docs/architecture.md) explains how the code is arranged and why.

In pull requests, start with what a person using the app will notice, in the vocabulary of that guide. Then say who can do it and who can't, and how that was tested.

## Layout

| Path | What it is |
|---|---|
| `cookbook_back-end/` | Go API. Nearly everything is one `package main`; the file name tells you the feature |
| `coobook_front-end/` | Astro + React. The folder name is misspelled; keep it, since CI and Docker use it |
| `coobook_front-end/src/pages/` | One `.astro` file per URL, each mounting a root from `src/app/` |
| `coobook_front-end/src/features/` | Feature UI and its API calls (`*Api.ts`); shared types are in `src/apiModels.ts` |
| `deploy/`, `compose.yaml`, `scripts/` | Caddy, containers, backup and restore |

## Commands

```sh
# from cookbook_back-end/
go test -run TestName .        # one test while working
go test ./... && go vet ./...  # before finishing

# from coobook_front-end/ (Node 22.23.4+; run npm ci first)
npx vitest run src/path/File.component.test.tsx
npm test && npm run lint && npm run build
npm run e2e                    # browser tests; needs Go and Playwright's Chromium
```

To run the app while working, copy `cookbook_back-end/.env.example` to `.env` beside it and set `COOKBOOK_ADMIN_EMAIL`. Then, in two terminals:

```sh
# from cookbook_back-end/
mkdir -p data && set -a && . ./.env && set +a && go run .
# from coobook_front-end/
npm run dev                    # http://localhost:4321
```

To sign in, set `COOKBOOK_EMAIL_COMMAND` to a script that saves its input, which contains the sign-in link.

## Rules that must hold

1. **The Go API is the only access control.** Hiding something in the UI is never enough.
2. **Reuse the read rule.** To check whether someone can read a recipe, use `readRecipeDetail`, `canReadRecipeWithQueryer`, or `recipeActorReadPredicate` in SQL. `canReadResource` alone is not enough for recipes: it doesn't check publication state.
3. **Visibility and publication are separate.** Anonymous reads need a public instance, `public` visibility, `published` state, and a recipe that isn't trashed. Administrators don't bypass content privacy.
4. **Never edit an applied migration.** The SQL constants are checksummed, including `schema` in `database.go`, so any edit stops existing databases from opening. Add a new numbered entry in `migrations.go`, and raise the expected version in `scripts/test_backup_actor_restore.py`.
5. **Recipe writes are one transaction.** Edits go through `commitRecipeMutation`: version check, recipe, revision, cookbook links, federation queue. Don't change recipe content without adding a revision, and don't drop the version check.
6. **Inside a transaction, query through `tx`, not `db`.** The pool has one connection, so using `db` while a transaction or open `rows` holds it will deadlock.
7. **Private responses are `no-store`.** Reading something you can't access returns `404 not_found`, not 403, so its existence doesn't leak.
8. **The site is static and has a strict content security policy.** No inline scripts, no third-party hosts, no user data at build time. Don't hand-edit CSP hashes; the build generates them.

## Common changes

**Add an API route.** There are two route tables. `routes.go` holds public routes and any needing recent sign-in. Everything else falls through to the `switch` in `apiHandler.ServeHTTP` (`api.go`), already behind session, same-origin and audit checks. Anything registered in `routes.go` must add its own wrappers.

**Add a recipe field.** Recipe columns are listed by hand in many queries. Check all of these: a new migration; `recipe`, `recipeInput` and `recipeRevision` in `api.go`; `recipe_mutation.go`; `content_queries.go`; `creator_profile_queries.go`; `public_recipe_detail.go`; `public_cookbooks.go`; `fork.go`; `media.go` (it writes revisions); `portability.go`; then `apiModels.ts`, `RecipeForm.tsx` and `RecipeDialog.tsx`. Federation's message format is closed, so leave the field out of it unless the task says otherwise.

**Add a page.** Add `src/pages/x.astro`, a root in `src/app/`, the route in `scripts/static-routes.mjs`, and the page in `deploy/cloudflare/worker.js.template`.

**Change who can see or do something.** Test the owner, a cookbook viewer, a cookbook editor, an unrelated signed-in account, an administrator, and a signed-out visitor.

## Keep it simple

- **Nothing has been released.** Don't write support for older versions: no upgrade paths, old file formats, fallbacks for older servers, or documentation of how things used to work. Replace the old way and delete it.
- Do the change asked for. Don't add a feature flag, capability check, compatibility path, or new state unless asked.
- Look for an existing helper, then the standard library or an existing dependency, before writing your own. Ask before adding a dependency.
- Don't extend or remove federation, snapshots, or Person actors unless the task names them.
- `unlisted` behaves like `private` for non-members. Don't turn it into link sharing unless asked.
- Never weaken or delete a test to get a pass. Say what failed.

## Documentation

Documents say what is true now. Update them in the same pull request as the behavior.

| What you have | Where it goes |
|---|---|
| What the app does, in plain words | `docs/how-it-works.md` |
| Installing, settings, looking after a server | `docs/self-hosting.md`, `docs/backup-and-recovery.md` |
| How the code is arranged, and why | `docs/architecture.md` |
| Exact rules or formats for one feature | `docs/recipe-publication.md`, `docs/creator-profiles.md`, `docs/export-format.md`, `docs/federation.md` |
| Rules for changing the code | This file |
| Ideas, plans, known gaps | A GitHub issue, never a document |
| What was tested, and progress | The pull request |

- Say each thing in one place and link to it. Extend one of these files before adding another.
- Leave out anything that goes stale by itself: line counts, dates checked, test results, "not yet", "recently".
- Write about the app, not about the people working on it.
- If a document and the code disagree, trust the code and fix the document.
