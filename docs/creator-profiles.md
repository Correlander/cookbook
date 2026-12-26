# Credits and creator profiles

Reference for how Cookbook records who made something. A credit is a label. It never gives anyone access, and it is never proof of identity.

## Profiles

Each account can have one profile: a public name, a short bio, and a visibility.

| Visibility | Who can read it |
|---|---|
| `private` (default) | Only its owner. Administrators can't |
| `instance` | Anyone signed in to this server, if it has a name |

Signed-out visitors can't open profiles. A profile page lists the recipes, cookbooks and courses credited to it, but only those the viewer can already open.

Names are at most 80 characters and bios 1,000 bytes. An empty private profile is made automatically when it is first needed. It never copies the account's display name.

| Address | Purpose |
|---|---|
| `GET`, `PUT /api/account/creator-profile` | Your own profile |
| `GET /api/creator-profiles/{id}` | Someone's profile, or `404` if you can't read it |
| `GET /api/creator-profiles/{id}/recipes`, `/cookbooks`, `/courses` | What is credited to it |

## Credits

The forms for recipes, courses and menus ask whose it is. The API takes the answer as `creator_attribution`:

| Kind | Meaning |
|---|---|
| `{"kind":"local_profile"}` | Mine. Linked to your profile, so it follows later name changes |
| `{"kind":"name_claim","name":"…"}` | Someone else's. Plain text, linked to nobody |
| `{"kind":"unknown"}` | No credit |

This can only be set at creation, so an edit can't quietly take credit. New cookbooks are always credited to the account that made them. A saved copy keeps the original's name text and ID, and credits the person who copied it as its **adapter**.

Two kinds of credit appear in `creator_attributions` on signed-in reads:

- **Local:** points at a profile here. Shown only if the viewer can read both the item and the profile.
- **External claim:** came from an imported file. It is unverified text and never links to a local profile, even if the IDs match.

The older `creator_name` text is separate and isn't merged with these. On a public recipe it is the only credit signed-out visitors see, so a recipe marked "mine" shows them no name.
