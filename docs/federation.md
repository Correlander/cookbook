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

**Failed deliveries** are retried 12 times, from one minute to six hours apart. After that they wait in the queue screen for an administrator to retry or discard.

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
