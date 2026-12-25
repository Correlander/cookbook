# Publishing a recipe

Reference for who can see a recipe and how it leaves the server. [How Cookbook works](how-it-works.md#what-happens-when-you-share-a-recipe) has the short version.

## Four separate settings

| Setting | Values | What it controls |
|---|---|---|
| Visibility | `private`, `unlisted`, `public` | Who may read the recipe on this server. `unlisted` is not a secret link: people without access get "not found" |
| Publication | `unpublished`, `published`, `withdrawn` | Whether signed-out visitors see a public recipe |
| Federation consent | `off`, `followers` | Whether the owner agrees to send it to [approved servers](federation.md) |
| Index eligibility | always `false` | Stored but unused. The API rejects `true` |

Changing one never changes another in the reader's favor. The recipe form combines the first two into one "Who can see it?" question, and the recipe page has a panel for the owner.

A signed-out visitor can read a recipe only if the instance is public, the recipe is `public` and `published`, and it isn't in the trash. A private instance only accepts private recipes.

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
    "publication_state": "published",
    "federation_mode": "off",
    "index_eligible": false
  }
}
```

## Changing

`GET /api/recipes/{id}/publication` returns the current settings and an `ETag`. `PUT` to the same address replaces all three of `publication_state`, `federation_mode` and `index_eligible`, and must send that value back unchanged in `If-Match`. This stops one browser tab from undoing a change made in another. The ETag also covers visibility and the instance's settings, so it goes stale when those change.

Allowed changes:

- `unpublished` → `published`
- `published` → `withdrawn`, which needs federation `off`. It can't go back to `unpublished`
- `withdrawn` → `published`

Publishing needs a public recipe on a public instance. `followers` also needs federation to be on, with an origin set.

| Response | Meaning |
|---|---|
| `404 not_found` | Missing, in the trash, or not yours |
| `428 precondition_required` | `If-Match` is missing |
| `400 invalid_precondition` | `If-Match` isn't exactly one strong ETag |
| `412 precondition_failed` | Something changed. Read it again; the new ETag is included |
| `400 invalid_publication_policy` | That change isn't allowed |
| `409 publication_unavailable`, `federation_unavailable` | Visibility or an instance setting doesn't permit it |
| `409 publisher_profile_required` | The owner needs a public name first |
| `409 index_submission_unavailable` | `index_eligible` was `true` |
| `503 federation_queue_unavailable` | The message to other servers couldn't be queued, so nothing changed |

## What other actions do

| Action | Effect |
|---|---|
| Make private or unlisted | Hidden at once. Other servers are told to remove it. Publication and consent are kept, so making it public again resumes them |
| Restore an old version | Restores content and visibility, not publication or consent |
| Move to trash | Published becomes withdrawn, and consent is turned off |
| Restore from trash | Stays withdrawn or unpublished, with consent off |
| Transfer to someone else | Published becomes withdrawn, and consent is turned off. The new owner decides afresh |

Copies people already downloaded can't be recalled.
