# Publishing a recipe

Reference for who can see a recipe and how it leaves the server. [How Cookbook works](how-it-works.md#what-happens-when-you-share-a-recipe) has the short version.

## Two separate settings

| Setting | Values | What it controls |
|---|---|---|
| Visibility | `private`, `public` | `private`: everyone with an account on this server. `public`: also signed-out visitors, once it is published |
| Publication | `unpublished`, `published`, `withdrawn` | Whether signed-out visitors see a public recipe |

Changing one never changes the other in the reader's favor. The recipe form combines them into one "Who can see it?" question, and the recipe page has a panel for the owner.

Without a [private link](#private-links), a signed-out visitor can read a recipe only if the instance is public, the recipe is `public` and `published`, and it isn't in the trash. A private instance only accepts private recipes.

## Who can change them

Only the recipe's owner. Cookbook editors and administrators can't, and get `404 not_found`.

**Going public needs confirmation.** Any request that makes a recipe public must include `"confirm_public_access": true`. This includes restoring an old version that was public.

**Publishing needs a name.** The account must have a [creator profile](creator-profiles.md) with a public name. Otherwise the API returns `409 publisher_profile_required`, and the page keeps what was typed and links to the profile form. The same applies to public cookbooks, courses and lessons, and to every affected owner when an administrator makes the instance public. Clearing the name later doesn't unpublish anything, but the next public change needs it again.

## Creating

`POST /api/recipes` makes a private, unpublished recipe by default. To publish at once:

```json
{
  "title": "Example recipe",
  "ingredients": [],
  "steps": [{ "text": "Prepare the dish." }],
  "visibility": "public",
  "confirm_public_access": true,
  "initial_publication": {
    "publication_state": "published"
  }
}
```

## Changing

`GET /api/recipes/{id}/publication` returns the current settings and an `ETag`. `PUT` to the same address takes `{"publication_state": "…"}`, and must send that value back unchanged in `If-Match`. This stops one browser tab from undoing a change made in another. The ETag also covers visibility and the instance's settings, so it goes stale when those change.

Allowed changes:

- `unpublished` → `published`
- `published` → `withdrawn`. It can't go back to `unpublished`
- `withdrawn` → `published`

Publishing needs a public recipe on a public instance.

| Response | Meaning |
|---|---|
| `404 not_found` | Missing, in the trash, or not yours |
| `428 precondition_required` | `If-Match` is missing |
| `400 invalid_precondition` | `If-Match` isn't exactly one strong ETag |
| `412 precondition_failed` | Something changed. Read it again; the new ETag is included |
| `400 invalid_publication_policy` | That change isn't allowed |
| `409 publication_unavailable` | Visibility or an instance setting doesn't permit it |
| `409 publisher_profile_required` | The owner needs a public name first |

## Private links

A private link opens one recipe for anyone who has it. It is separate from both settings above, and changing them doesn't affect it.

| Request | Who | What it does |
|---|---|---|
| `GET /api/recipes/{id}/share-link` | Recipe owner | Says whether the site allows links (`allowed`), and when this recipe's link was made (`created_at`) |
| `POST /api/recipes/{id}/share-link` | Recipe owner | Makes a link and stops the one before. Only this reply holds the `token` |
| `DELETE /api/recipes/{id}/share-link` | Recipe owner | Stops the link |
| `GET /api/public/shared-recipe` | Anyone with the link | The recipe, with the same fields as a public one |
| `GET /api/public/shared-recipe/photo` | Anyone with the link | Its photo |

The link is `/shared#<token>`. Browsers don't send the part after `#`, so it stays out of server logs, and the page sends it as `Authorization: Bearer <token>`. The server stores only its SHA-256 hash.

Everyone but the owner gets `404 not_found` when managing a link. A missing, wrong, replaced or stopped link also gets `404 not_found`, and so does any link while the site doesn't allow them. Making one then answers `409 share_links_disabled`.

## What other actions do

| Action | Effect |
|---|---|
| Make private | Hidden from signed-out visitors at once, and gone from sites that follow it at their next check. Publication is kept, so making it public again resumes it |
| Restore an old version | Restores content and visibility, not publication |
| Move to trash | Published becomes withdrawn. A private link stops |
| Restore from trash | Stays withdrawn or unpublished |
| Transfer to someone else | Published becomes withdrawn, and a private link stops. The new owner decides afresh |

Copies people already downloaded can't be recalled.
