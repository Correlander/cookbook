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
golangci-lint run              # finds unchecked errors and unused code; settings in .golangci.yml

# from coobook_front-end/ (Node 22.23.4+; run npm ci first)
npx vitest run src/path/File.component.test.tsx
npm test && npm run lint && npm run build
npm run e2e                    # browser tests; needs Go and Playwright's Chromium
```

Photos need libvips: `apt-get install libvips-tools libheif-plugin-libde265`, or `brew install vips`. Without it, the photo tests fail and the app can't save photos.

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
2. **Reuse the read rule.** To check whether someone can read a recipe, use `readRecipeDetail`, `canReadRecipeWithQueryer`, or `recipeActorReadPredicate` in SQL. Everyone with an account may read every recipe, cookbook and menu that isn't trashed; a cookbook role only decides who may add or edit. For signed-out visitors, `canReadResource` alone is not enough for recipes: it doesn't check publication state.
3. **Visibility and publication are separate.** Anonymous reads need a public instance, `public` visibility, `published` state, and a recipe that isn't trashed. Being an administrator gives no extra access: private courses and private creator profiles stay with their owner.
4. **The tables are defined once, in `schema.sql`.** Change them there. Nothing has been released, so there are no upgrade steps, and a database made with other tables is refused: delete your local one after a change.
5. **Recipe writes are one transaction.** Edits go through `commitRecipeMutation`: version check, recipe, revision, cookbook links. Don't change recipe content without adding a revision, and don't drop the version check.
6. **Inside a transaction, query through `tx`, not `db`.** The pool has one connection, so using `db` while a transaction or open `rows` holds it will deadlock.
7. **Private responses are `no-store`.** Reading something you can't access returns `404 not_found`, not 403, so its existence doesn't leak.
8. **The site is static and has a strict content security policy.** No inline scripts, no third-party hosts, no user data at build time. Don't hand-edit CSP hashes; the build generates them.

## Common changes

**Add an API route.** Add one line to `apiRoutes` in `routes.go`: method and address, who may use it, and the handler. That access level only covers sign-in; the handler still checks what this person may see or change.

**Add a recipe field.** Recipe columns are listed by hand in many queries. Check all of these: `schema.sql`; `recipe`, `recipeInput` and `recipeRevision` in `api.go`; `recipe_mutation.go`; `content_queries.go`; `creator_profile_queries.go`; `public_recipe_detail.go`; `public_cookbooks.go`; `fork.go`; `media.go` (it writes revisions); `portability.go`; then `apiModels.ts`, `RecipeForm.tsx` and `RecipeDialog.tsx`. Decide explicitly whether other sites get it: they read recipes in the form `recipe_page_data.go` writes, from the list in `catalogue.go`, and `following.go` reads them back.

**Read something from the server in the site.** Describe the reply as a schema in `src/apiModels.ts` and read it with `readReply` from `src/shared/reply.ts`. The type comes from the schema, so don't write either by hand. When the page shows an error although the request worked, the browser console names the field that didn't fit. In tests, start from the samples in `src/test/samples.ts`.

**Add a page.** Add `src/pages/x.astro`, a root in `src/app/`, the route in `scripts/static-routes.mjs`, and the page in `deploy/cloudflare/worker.js.template`.

**Change who can see or do something.** Test the owner, a cookbook viewer, a cookbook editor, an unrelated signed-in account, an administrator, and a signed-out visitor.

## Keep it simple

- **Nothing has been released.** Don't write support for older versions: no upgrade paths, old file formats, fallbacks for older servers, or documentation of how things used to work. Replace the old way and delete it.
- Do the change asked for. Don't add a feature flag, capability check, compatibility path, or new state unless asked.
- Look for an existing helper, then the standard library or an existing dependency, before writing your own. Ask before adding a dependency.
- Following is the only way recipes move between sites. It reads other sites through `buildOutboundClient`, which refuses private network addresses; use that for any new outside request.
- A private link opens one recipe and its photo, through `share_link.go` only. Don't add it to the general read rules, or let it open history, cookbooks, copies or embeds.
- Never weaken or delete a test to get a pass. Say what failed.

## Documentation

Documents say what is true now. Update them in the same pull request as the behavior.

| What you have | Where it goes |
|---|---|
| What the app does, in plain words | `docs/how-it-works.md` |
| Installing, settings, looking after a server | `docs/self-hosting.md`, `docs/backup-and-recovery.md` |
| How the code is arranged, and why | `docs/architecture.md` |
| Exact rules or formats for one feature | `docs/recipe-publication.md`, `docs/creator-profiles.md`, `docs/export-format.md` |
| Rules for changing the code | This file |
| Ideas, plans, known gaps | A GitHub issue, never a document |
| What was tested, and progress | The pull request |

- Say each thing in one place and link to it. Extend one of these files before adding another.
- Leave out anything that goes stale by itself: line counts, dates checked, test results, "not yet", "recently".
- Write about the app, not about the people working on it.
- If a document and the code disagree, trust the code and fix the document.
