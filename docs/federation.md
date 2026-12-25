# Federation

Reference for exchanging recipes between servers whose administrators have approved each other. It is off by default, and most sites don't need it: to read someone else's public cookbook, [follow it](how-it-works.md#following-a-cookbook-on-another-site) instead.

## What it does

When an owner agrees, their public recipe is sent to each approved server, along with later changes and its removal. Receiving servers keep a separate read-only copy.

It never sends private or unlisted recipes, cookbooks, accounts, photos, step times or edits to someone else's recipe. There is no automatic discovery, and it isn't ActivityPub.

A recipe is sent only while **all** of these hold, checked again at each delivery:

- the instance is public and federation is on
- the recipe is public, published and not trashed
- its owner has set federation consent to `followers`
- the receiving server is enabled and has an active key

When one stops being true, a removal message is queued. It can't erase copies or backups already made elsewhere.

## Setting it up

Both sides do this. It needs a public HTTPS address, and the administrator needs a sign-in from the last ten minutes.

1. Set `COOKBOOK_FEDERATION_ORIGIN` to your address and restart. It can never change once federation has been turned on, because other servers identify your recipes by it.
2. In the app's federation settings, copy your public key and key ID, and swap them with the other administrator through a channel you both trust.
3. Add the other server, add its key, then enable it.
4. Turn on federation for the instance.

**Changing your key:** stage a new key, give it to every other server, activate it, check that deliveries arrive, then have them revoke the old one. If the app reports `federation_key_rotation_outcome_unknown`, don't retry. Compare the active and pending fingerprints shown there with the ones from before. Active now equal to the old pending one means it worked.

**Pausing or removing a server:** disabling it drops waiting messages; enabling it again sends the current state. Revoking its last key also disables it.

**Failed deliveries** are retried 12 times, from one minute to six hours apart. After that they wait in the queue screen for an administrator to retry or discard.

## Messages

A message is JSON of at most 2 MiB, sent to `POST /api/federation/inbox`:

```json
{
  "protocol": "cookbook-exchange",
  "schema_version": 1,
  "event_id": "32 lowercase hex characters",
  "event_type": "recipe.snapshot",
  "source_origin": "https://cookbook.example",
  "object_id": "https://cookbook.example/federation/recipes/0123456789abcdef0123456789abcdef",
  "sequence": 1,
  "occurred_at": "2026-10-31T12:00:00Z",
  "attribution": {"creator_name": "A. Cook"},
  "recipe": {
    "title": "Tomato soup",
    "description": "A short note",
    "ingredients": [{"name": "tomatoes", "quantity": "4", "notes": "ripe"}],
    "steps": [{"text": "Simmer."}],
    "servings": 4,
    "prep_time_minutes": 10,
    "cook_time_minutes": 25,
    "tags": ["soup"]
  }
}
```

- `recipe.snapshot` is the first publication or a republication, `recipe.update` a change, and `recipe.tombstone` a removal with no recipe or credit in it.
- **The field list is closed.** Unknown fields, duplicate keys and out-of-range values are rejected, so a new recipe field can't be added to this format without breaking existing servers.
- **`sequence` decides order**, not the date. It goes up for each recipe and never resets, even after a removal.

### Personal retention (version 2)

An administrator can switch a server's `exchange_profile` from `v1` to `exchange-v2-retention`. In this format an owner can separately state that recipients may keep a private personal copy after an ordinary withdrawal. That statement is what lets someone on the receiving server save a **snapshot**. Withdrawal messages are called `recipe.withdrawal`.

The profile only selects the format. It grants nothing by itself. Switching back to `v1` closes current grants but leaves copies people already saved. Revoking the server's last key resets it to `v1`.

## Security

| Risk | Protection |
|---|---|
| Something private is sent | The message is built from a fixed list of public fields, using the same rules as public reading, and checked again on delivery |
| A forged or altered message | Ed25519 signatures ([RFC 9421](https://www.rfc-editor.org/rfc/rfc9421.html)) over the method, address, type, length and body digest ([RFC 9530](https://www.rfc-editor.org/rfc/rfc9530.html)). Verified before the body is parsed, against keys an administrator added by hand |
| A message sent twice, or late | The signature must be under five minutes old and its nonce unused. Event IDs are remembered, and an old sequence is refused |
| Being tricked into contacting an internal machine | Only configured HTTPS names. Private and local addresses are refused at connection time, and redirects aren't followed |
| Someone filling the disk | Limits per server and overall, on messages, recipes and nonces. When full, the sender is told to retry later |
| A slow or dead server | Deliveries are queued separately from saving, one at a time, with a ten-second limit. The queue holds 1,000 messages per server and 10,000 in all |

An administrator can see use and raise the limits. Deleting a server doesn't free its share, because the record of what was received is what prevents replays.

The signing key is a file in `secrets/` readable only by the app. It is never in the database, but it **is** in [backups](backup-and-recovery.md).

Tests cover two separate databases exchanging messages in one process. They don't cover two servers over the public internet, so check a real delivery before relying on it.

## Present in the code but not used

The database can hold a *Person actor*, a public identity for an account, and there is code to read ActivityPub messages. Nothing in the running app creates or uses either. Backup and restore still check actors.
