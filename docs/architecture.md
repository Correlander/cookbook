# Architecture

How the code is arranged and why. Read [How Cookbook works](how-it-works.md) first for the vocabulary. The rules a change must not break are in [AGENTS.md](../AGENTS.md); this page explains the shape behind them.

## The pieces

| Piece | Job |
|---|---|
| **Caddy** (`deploy/`) | Serves the built pages. Passes `/api/*` and `/healthz` to Go on the same address |
| **Pages** (`coobook_front-end/`) | Astro builds one HTML file per URL. React runs in the browser and calls the API |
| **Go API** (`cookbook_back-end/`) | Every rule: sign-in, access, validation, storage, background work |
| **SQLite and `media/`** | All data. One database file, and a folder of photos |
| **Marketing site** (`marketing-site/`) | A separate static page. Not part of the app |

### Why it is built this way

- **One Go program and one database file** keep self-hosting cheap: a family can run it on a small machine and back it up as one archive.
- **Pages contain no user data.** They are the same for everyone, so a caching mistake can't leak a private recipe. The browser asks the API what this person may see. The one exception is `/recipe`: Caddy adds the recipe's schema.org data, from `/api/public/recipe-page-data`, and only when a signed-out visitor could read the recipe.
- **Same address for pages and API** means strict same-origin checks and cookies, with no cross-site access to configure.

## Go API

Nearly everything is one `package main`, with a file per feature. Menu storage is a separate package, `internal/menus`.

A request passes through these layers:

1. `securityHeaders` and a guard that rejects ambiguous `/api` paths.
2. The route list, `apiRoutes` in `routes.go`. Each line names the address, the handler, and who may use it: `anyone`, `signedIn` or `recentlySignedIn`.
3. `requireAccess` applies that level. It also checks that a change came from this site's own pages, and records changes by signed-in people in the audit log.
4. The feature's handler, which checks access, validates, and writes in one transaction.

### Data

SQLite runs with write-ahead logging, foreign keys on, and **one connection**. One connection makes write ordering simple, but code that asks for a second one while holding the first will hang.

The tables are defined once, in `schema.sql`. An empty database is filled from it, and the server refuses to start with a database whose tables differ.

### Access

- `policy.go` has the basic rules. Recipe reads also check publication and trash, in `content_queries.go`.
- Lists apply access in SQL, before counting and paging, so totals don't reveal hidden items.
- Accounts, administrators, the instance owner, recipe owners and credited creators are five separate ideas. None implies another.
- Bookmarks and menu entries are pointers. They are re-checked on every read, and become "unavailable" without saying what they pointed to.

### Photos

`convertPhoto` in `photo.go` runs every new photo through [libvips](https://www.libvips.org/), using its command line tools. They come from the system's packages, so the Go program still builds without C code, and a hostile or huge photo is opened in a separate process. Only the picture is written to the new file, so there is no list of hidden details to keep up to date.

### Saving a recipe

`commitRecipeMutation` writes the recipe, its revision and its cookbook links in one transaction, after checking the version number. If any part fails, nothing is saved.

### Background work

Started in `main.go`: sign-in cleanup (hourly), trash and history cleanup (daily), and checking followed sites (hourly).

### Requests to other sites

Following uses the HTTP client from `buildOutboundClient`. It only connects over verified HTTPS to public internet addresses, checks the address at connection time, ignores proxy settings, and doesn't follow redirects. Use it for anything that contacts an address a person typed in.

Copying a recipe from a website uses `buildImportClient`, which is the same client with one difference: it follows up to five redirects, and holds each new address to the same rules. `recipe_import.go` fetches the page, within limits on size, time and how often one person may ask. `recipe_page_read.go` finds the recipe in it. Neither saves anything.

## Pages

- `src/pages/` has one file per URL. Each mounts a root from `src/app/`, and roots don't depend on each other. `scripts/static-routes.mjs` lists every page, and a test fails if one is missing.
- `src/features/` has the UI and API calls by feature. `src/apiModels.ts` has a schema for each server reply, and the types come from it.
- Item pages take the ID in the query, such as `/recipe?id=…`, because the pages are built before any recipe exists.
- `GET /api/public/config` tells the pages which sign-in methods and optional features are on. It is for display. The API enforces the rules regardless.

The build works out a content security policy for each page from the scripts and styles in it, and writes it for Caddy (`static-csp.caddy`) and other hosts (`_headers`). It fails on inline scripts and event-handler attributes. Go sets its own policy on API responses.

A meal in progress is one JSON value per menu, in `meal_plans`, which `meal_plan.go` reads and changes. Each tap is one small change made inside a transaction, so two people's taps don't overwrite each other. Open pages ask for the plan every three seconds (`useMealPlan.ts`). The plan leaves out dishes whose recipe the reader can't open, and its changes stay out of the audit log.

## Tests

| Kind | Where | What it is for |
|---|---|---|
| Go tests | `cookbook_back-end/*_test.go` | Access rules, storage, imports. `household_journeys_test.go` follows everyday family use |
| Page tests | `src/**/*.test.ts(x)` | One component or helper at a time |
| Tooling tests | `coobook_front-end/scripts/*.test.mjs` | Security headers, the static host and the test runners |
| Browser tests | `coobook_front-end/e2e/` | Whole journeys against a real API with throwaway data |
| Container tests | `npm run test:caddy` | The same journeys through the real Caddy and Go images |
| Backup tests | `scripts/test_*.py` | Backup and restore, including a real restore in containers |

CI runs all of them on every pull request.
`npm run e2e` starts and removes everything it needs. The container tests need images built from the code you want to test:

```sh
docker compose build
# from coobook_front-end/
npm run test:caddy -- --engine docker --frontend-image cookbook-frontend --backend-image cookbook-cookbook --browser
```

Add `--browser-grep PATTERN` to run a few, or `--private-report-dir NEW_DIR` to keep the full report. Without `--browser` it only checks that Caddy and Go are connected correctly.
