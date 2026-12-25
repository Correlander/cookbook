# How Cookbook works

This is the plain-language guide for the person who owns the project. You don't need to read code to follow it. It describes what the code does today, including the awkward parts, not what is planned. Sizes and behavior were checked against the code in December 2026.

## The short version

Cookbook is a website with one program behind it and one database file.

```mermaid
flowchart LR
  B[Your browser] --> C[Caddy<br/>front door]
  C -->|pages, styles, scripts| S[Pre-built pages<br/>Astro + React]
  C -->|/api requests| G[Go program<br/>all the rules]
  G --> D[(SQLite<br/>one database file)]
  G --> P[Photo folder]
```

- **The pages** are built once and are the same for everyone. They contain no recipes. After a page loads, it asks the Go program who you are and what you can see.
- **Caddy** is the front door. It hands out the pages and passes anything starting with `/api` to the Go program.
- **The Go program** decides everything that matters: who you are, what you can read, what you can change. Hiding a button on a page is a convenience. The Go program is the lock.
- **SQLite** is a database kept in a single file. Photos sit next to it in a folder. The federation signing key sits in a third place, the `secrets` folder. A full backup needs all three.

The program also does housekeeping while it runs: it empties old trash and history once a day, clears expired sign-ins once an hour, reads followed cookbooks on other sites about once an hour, and checks for recipes to send to other servers every five seconds, even when federation is off.

## Words that sound alike

Most confusion about this app comes from these.

| Word | What it means here |
|---|---|
| **Instance** | One running copy of Cookbook, with its own people and recipes |
| **Recipe owner** | The account that controls a recipe. Not necessarily who invented it |
| **Creator / credit** | A label saying who made a recipe. It gives nobody any access |
| **Instance owner** | The account that controls the server's identity and who is an administrator |
| **Administrator** | Can manage people and settings. Cannot read other people's private recipes |
| **Cookbook member** | Someone invited into a cookbook. They can read every recipe in it, private ones included |
| **Visibility** | Who a recipe is meant for: private, unlisted or public |
| **Published** | A second switch, separate from visibility. A recipe must be public *and* published before strangers see it |
| **Bookmark** | A pointer to someone else's recipe. If you lose access, the bookmark goes blank |
| **Copy** (called *fork* in code) | Your own separate recipe, which you can edit. Photos are not copied |
| **Following** | This site reads a public cookbook on another Cookbook site and keeps an up-to-date, read-only copy for its own people |
| **Snapshot** | A private frozen copy of a recipe that came from another server |
| **Export** | One person's recipes in a file, to take elsewhere |
| **Backup** | The entire server: everyone's data, photos and keys |

## What happens when you save a recipe

1. The form collects each ingredient as an amount, a name and a note. Pasting a list splits it into one row per line. The first time you add your own recipe, it also offers to show your name to other signed-in people.
2. The page sends it to the Go program, which checks that you are signed in and that the request came from this site.
3. The program checks the content (has a title, isn't enormous) and checks that you may edit this recipe.
4. It checks the **version number**. If someone else saved since you opened the form, your save is refused, so you can't silently overwrite their work.
5. It then writes everything as **one all-or-nothing step**, called a transaction: the recipe, a full copy for the version history, which cookbooks it belongs to, and any message queued for other servers. If one part fails, none of it is saved.
6. The page shows the saved recipe that the program sends back.

A photo is uploaded separately, after the recipe is saved. That is why a new recipe with a photo starts at version 2, and why a photo can fail while the recipe is safe. When that happens the form stays open and says so, and trying again adds the photo to the same recipe.

## What happens when you share a recipe

There are four separate ways to share, each with its own rules.

**With people you know: put it in a cookbook.** Invite someone to a cookbook and they can read everything in it. A **viewer** can read. An **editor** can also add their own recipes, so a family can fill one cookbook together. The app gives you an invitation link to pass on yourself; it doesn't email it. The person then signs in by email link to accept, so invitations only work if the server has email set up.

**With anyone: make it public.** All four of these must be true:

1. The instance allows public browsing. This is off by default.
2. The recipe's visibility is public.
3. The recipe is published.
4. The recipe isn't in the trash.

Publishing also requires you to have a creator profile with a name.

**Share** on a recipe copies its link and says who can open it. For a public recipe, that one link works for people and for other recipe apps: the page carries the recipe in schema.org's standard form, which many recipe apps can import. A recipe that isn't public carries nothing extra, even when its owner opens it.

**With other Cookbook sites: let them follow a cookbook.** Following works like a podcast. If your site allows public browsing and a cookbook is public, someone who runs another Cookbook site can paste the cookbook's address into theirs. There is no separate switch: whatever a stranger can read in that cookbook can be followed, and nothing else is included. See [Following a cookbook on another site](#following-a-cookbook-on-another-site).

**With another server: federation.** This is off by default. An administrator on each side approves the other server and exchanges keys. The recipe must pass the four rules above, and its owner must also agree to send it. The program then queues signed messages and retries until they arrive.

### Following a cookbook on another site

- **Who chooses.** The instance owner and administrators add and remove followed cookbooks, on the Cookbooks page. Everyone signed in to the site can read them. Signed-out visitors can't.
- **What you see.** Followed cookbooks sit under their own "Following" heading, always with the other site's address. Their recipes can be read and cooked from, but not edited, and they never mix with your family's own recipes. They can't be put straight into a menu, and the Library's search doesn't find them.
- **Saving your own copy.** Anyone signed in can save a copy of a followed recipe. The copy is theirs, private and editable, and can go into a menu. It keeps the cook's name and a link to the original. It doesn't follow later changes, and it stays if the cook takes the original back. The photo isn't copied.
- **Staying up to date.** Your site asks the other one for changes about once an hour. New and changed recipes are marked for two weeks.
- **When a cook takes something back.** If a recipe or the whole cookbook stops being public, it disappears from your site at the next check. That relies on your site running this app as it is. Nobody can force a copy off someone else's computer, so treat anything public as copyable.
- **When the other site is down.** The recipes you already have stay, with a note saying when they were last read. Photos are fetched when someone looks at them, so those are missing until it returns.
- **What the other site learns.** Only that your server asked. It isn't told who your people are or what they read, though it can see when a photo is fetched.

This is separate from federation. It needs no keys, approval or accounts on the other side.

### Things that may surprise you

- **"Unlisted" is not "anyone with the link".** Someone outside the cookbook who has the link gets "not found". In practice, unlisted behaves like private.
- **A cookbook's owner and editors can change someone else's recipe only if that person allows it.** The recipe's owner ticks "Editors of these cookbooks can edit this recipe" on the recipe form. It is off by default, covers every cookbook the recipe is in, and turns off again when the recipe is transferred. Only the owner can change the photo.
- **You can only add your own recipes to a cookbook.** Everyone in the cookbook can read a recipe once it's there, including the cookbook's owner. It still belongs to the person who added it.
- **Two people can take a recipe out of a cookbook:** the recipe's owner, on the recipe form, and the cookbook's owner, on the cookbook page. The recipe itself isn't deleted. When someone is removed from a cookbook, their recipes leave it too.

## Where the complexity sits

The Go program is about 25,800 lines, with slightly more than that again in tests.

| Area | Rough size | Is it on? |
|---|---|---|
| Exchange with other servers, including snapshots and future public identities | 8,300 lines, about a third | Off by default |
| Following cookbooks on other sites | 780 lines | Yes, but nothing is followed until someone adds it |
| Personal export and import | 2,600 lines | Always |
| Everything else: recipes, cookbooks, sign-in, publishing, credits, bookmarks, courses, menus, settings | 14,800 lines | Courses are off by default |

Three things make it harder to follow than its size suggests:

- **Features reach into each other.** Saving any recipe runs through federation code, even with federation off. If that code fails, the save fails.
- **The same rule is written in several places.** "Who can read this recipe?" appears in several forms. That has caused a bug before: copying missed half the rule, so people could copy recipes they couldn't open.
- **Some code isn't connected to anything.** Public identities (*Person actors*) and the ActivityPub message reader have tests, but nothing in the running app uses them.

## How to steer an AI working on this

The rules for AI tools are in [`AGENTS.md`](../AGENTS.md). They load automatically in Claude Code and many other tools. You can ask for things in ordinary words. These habits help most:

- **Say what a person should be able to do**, not which file to change. "My partner can fix a typo in a recipe in our shared cookbook" is better than "update edit policy".
- **Say who must not be able to.** "…but people with view access still can't." Access is where mistakes hurt.
- **Name the area and what is off limits.** "Only the recipe form. Don't touch federation."
- **Ask for the plan first** when a change affects saving, sharing, or the database.
- **Ask what you can click to check it**, and which test proves the "must not" part.

Be cautious if a change edits an old database migration, relaxes an access check, deletes a test to make it pass, or adds a new meaning for "share" or "save".

## Where to read more

These go deeper and are written for engineers: [architecture](../ARCHITECTURE.md), [recipe publication](recipe-publication.md), [creator profiles](creator-profiles.md), [backup and recovery](backup-and-recovery.md), and the [federation protocol](../FEDERATION_PROTOCOL.md). Where a document and the code disagree, trust the code.
