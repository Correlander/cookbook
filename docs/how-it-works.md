# How Cookbook works

This guide explains what Cookbook does and the words it uses, without needing to read code. It describes the app as it is today, including the awkward parts.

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
- **SQLite** is a database kept in a single file. Photos sit next to it in a folder. A full backup needs both.

The program also does housekeeping while it runs: it empties old trash and history once a day, clears expired sign-ins once an hour, and reads the other sites it follows about once an hour.

## Words that sound alike

Most confusion about this app comes from these.

| Word | What it means here |
|---|---|
| **Instance** | One running copy of Cookbook, with its own people and recipes |
| **Recipe owner** | The account that controls a recipe. Not necessarily who invented it |
| **Creator / credit** | A label saying who made a recipe. It gives nobody any access |
| **Instance owner** | The account that controls the server's identity and who is an administrator |
| **Administrator** | Can manage people and settings. Reads what every member can, and can't change other people's recipes |
| **Cookbook member** | Someone invited into a cookbook, as a viewer or an editor. Only editors can add recipes to it |
| **Visibility** | Who a recipe or cookbook is for. Private means everyone with an account on this site; public can also mean strangers |
| **Private link** | An address that lets anyone who has it read one recipe, without an account |
| **Published** | A second switch, separate from visibility. A recipe must be public *and* published before strangers see it |
| **Member of the site** | Anyone with an account here. They can read every recipe, cookbook and menu. If the site allows open registration, that is anyone who signs up |
| **Bookmark** | A pointer to someone else's recipe. If the recipe is deleted, the bookmark goes blank |
| **Copy** (called *fork* in code) | Your own separate recipe, which you can edit. Photos are not copied |
| **Following** | This site reads what another Cookbook site shares and keeps an up-to-date, read-only copy for its own people. It can follow the whole site, a cookbook or a single recipe |
| **Catalogue** | One list of every public recipe on a site, for other sites and programs to read |
| **Export** | One person's recipes in a file, to take elsewhere |
| **Backup** | The entire server: everyone's data and photos |

## What happens when you save a recipe

1. The form collects each ingredient as an amount, a name and a note. Pasting a list splits it into one row per line. The first time you add your own recipe, it also offers to show your name to other signed-in people.
2. The page sends it to the Go program, which checks that you are signed in and that the request came from this site.
3. The program checks the content (has a title, isn't enormous) and checks that you may edit this recipe.
4. It checks the **version number**. If someone else saved since you opened the form, your save is refused, so you can't silently overwrite their work.
5. It then writes everything as **one all-or-nothing step**, called a transaction: the recipe, a full copy for the version history, and which cookbooks it belongs to. If one part fails, none of it is saved.
6. The page shows the saved recipe that the program sends back.

A photo is uploaded separately, after the recipe is saved. That is why a new recipe with a photo starts at version 2, and why a photo can fail while the recipe is safe. When that happens the form stays open and says so, and trying again adds the photo to the same recipe.

The program doesn't store the photo file itself. It draws the picture again as a WebP: upright, in standard colors, and at most 2400 pixels wide and high. A photo straight from a phone is fine, including an iPhone's HEIC, up to 25 MiB. Drawing it again also leaves behind what phones hide in the file, such as where and when it was taken. Anything visible in the picture stays, such as a street sign. Photos in an import go through the same step, unless the file holds nothing but the picture already.

## Cooking a whole meal

A **menu** is a list of recipes for one meal. Everyone with an account on the site can open every menu and cook from it. Only the person who made it can change its dishes, name or notes, or delete it. Signed-out visitors never see menus.

**Cook this meal** takes a serving time and counts back to say when to start each dish, then shows every dish on one screen.

- **How long a dish takes.** If every step has minutes, it uses those. Otherwise it uses the recipe's prep and cook times.
- **Clashes.** Steps can be marked as hands-off, such as baking. The plan warns when two dishes need your hands at once, and names dishes it can't check because a step has no minutes. It only warns. It doesn't move start times.
- **Shopping list.** It combines the ingredients of every dish for the number of people you choose. It adds amounts only when the units match, and never converts between units.
- **Cooking together.** The serving time, number of people, progress and shopping ticks are shared. Anyone on the site can change them, and other open phones show it within a few seconds. If two people move the same dish at once, the second is told and sees where it is. It needs a connection: when a tap can't be saved, the page says so and takes it back.
- **When it starts afresh.** Six hours after the serving time, the time, progress and ticks clear. The number of people stays. Without a serving time, they stay until someone starts over or unticks them.
- **Changing a recipe while it's being cooked.** Progress is a step number, so if steps are added or removed, check where you are.

If a dish's recipe goes to the trash, the dish keeps its place and notes but shows as no longer available, and its ingredients and progress are left out. They return if the recipe is restored.

## What happens when you share a recipe

Everyone with an account on your site can already read every recipe and cookbook on it, as soon as it is saved. There is no way to hide a recipe from them. Only you can change your recipe or see its version history, unless you let the editors of its cookbooks edit it. The ways below go further.

**With someone new: invite them.** Invite them to a cookbook. They get an account, so they can read the whole site, and the cookbook appears in their Library. As a **viewer** they can't add to it. An **editor** can add their own recipes, so a family can fill one cookbook together. The app gives you an invitation link to pass on yourself; it doesn't email it. The person then signs in by email link to accept, so invitations only work if the server has email set up.

**With someone who has no account: a private link.** The recipe's owner can choose **Share**, then **Make a private link**. Anyone who has that link can read the recipe, see its photo and cook from it, even on a private site.

- **Who allows it.** A site manager turns on "Let people share a recipe by private link" in instance settings. It is off by default. Turning it off stops every link, and turning it on again brings them back.
- **What it opens.** That one recipe, always the latest version. Not its history, its cookbooks or anything else, and it can't be edited, copied or embedded through the link. The recipe doesn't appear in any list or search because of it.
- **How to stop it.** Choose **Stop sharing**, or make a new link, which stops the old one. A recipe has one link at a time. It also stops when the recipe goes to the trash or to a new owner. Making the recipe public or private doesn't change it.
- **It is shown once.** The site keeps only a fingerprint of the link, so copy it when you make it. If you lose it, make a new one.
- **Whoever has it can pass it on.** Stopping a link can't take back what someone already saved.

**With anyone: make it public.** All four of these must be true:

1. The instance allows public browsing. This is off by default.
2. The recipe's visibility is public.
3. The recipe is published.
4. The recipe isn't in the trash.

Publishing also requires you to have a creator profile with a name. Visitors see that name on public recipes you marked as yours.

**Share** on a recipe copies its link and says who can open it. For a public recipe, that one link works for people and for other recipe apps: the page carries the recipe in schema.org's standard form, which many recipe apps can import. A recipe that isn't public carries nothing extra, even when its owner opens it.

**Inside a blog post: an embed.** Site managers can turn on "Let other websites show our public recipes" in instance settings; it is off by default. **Share** on a public recipe then also offers code to paste into a page on any website. It shows a small card or the full recipe, always with a link back, and it follows later changes. It only ever shows what a signed-out visitor can read. To keep a popular post from flooding your site, an embed is a small page with a shrunken photo, and browsers keep it for an hour. So after you change a recipe, make it private or turn embeds off, someone who already loaded it may see the old version for up to an hour. Browsers also refuse to show your recipe photos on other websites outside an embed.

**With other sites: the catalogue.** If your site allows public browsing, it also publishes one list of its public recipes and cookbooks, at `/api/public/catalogue`. It uses the standard JSON Feed form, so feed readers and other programs can read it, and each entry carries the same schema.org recipe as the recipe's own page. Someone who runs another Cookbook site can choose from it what to follow. There is no separate switch: the catalogue holds what a stranger can already read, and nothing else. A site without public browsing has no catalogue. See [Following another site](#following-another-site).

### Following another site

- **Who chooses.** The instance owner and administrators choose, on the Cookbooks page. Everyone signed in to the site can read what is followed. Signed-out visitors can't.
- **What to choose.** Paste the address of the other site, or of a cookbook or recipe on it, and tick what you want. The whole site or a whole cookbook also brings the recipes added later. A single recipe stays up to date and brings nothing else. "Change what we follow" opens the same list again.
- **What you see.** Followed cookbooks sit under their own "Following" heading, always with the other site's address. Their recipes can be read and cooked from, but not edited, and they never mix with your family's own recipes. They can't be put straight into a menu, and the Library's search doesn't find them.
- **Saving your own copy.** Anyone signed in can save a copy of a followed recipe. The copy is theirs, private and editable, and can go into a menu. It keeps the cook's name and a link to the original. It doesn't follow later changes, and it stays if the cook takes the original back. The photo isn't copied.
- **Staying up to date.** Your site asks the other one for changes about once an hour. New and changed recipes are marked for two weeks.
- **When a cook takes something back.** If a recipe, a cookbook or the whole site stops being public, it disappears from your site at the next check. Your choice is remembered, so it comes back if it is shared again. That relies on your site running this app as it is. Nobody can force a copy off someone else's computer, so treat anything public as copyable.
- **When the other site is down.** The recipes you already have stay, with a note saying when they were last read. Photos are fetched when someone looks at them, so those are missing until it returns.
- **What the other site learns.** Only that your server asked. It isn't told who your people are or what they read, though it can see when a photo is fetched.

The other side needs no keys, approval or accounts.

A long catalogue comes in pages, and your site always reads all of them. So following a whole site or cookbook brings every public recipe in it, and one that is missing really was taken back. If any page can't be read, nothing changes until the next check. A page holds up to 2,000 recipes or 8 MB, and your site reads up to 10 pages. A larger site can't be followed.

### Things that may surprise you

- **A recipe's ordinary address is not a private link.** Someone without an account gets "not found" there. Only the link from **Make a private link** opens it for them.
- **A cookbook's owner and editors can change someone else's recipe only if that person allows it.** The recipe's owner ticks "Editors of these cookbooks can edit this recipe" on the recipe form. It is off by default, covers every cookbook the recipe is in, and turns off again when the recipe is transferred. Only the owner can change the photo.
- **A cookbook doesn't limit who can read.** It groups recipes and says who can add to them. Removing someone from a cookbook doesn't stop them reading it, because they still have an account.
- **You can only add your own recipes to a cookbook.** A recipe still belongs to the person who added it.
- **Two people can take a recipe out of a cookbook:** the recipe's owner, on the recipe form, and the cookbook's owner, on the cookbook page. The recipe itself isn't deleted. When someone is removed from a cookbook, their recipes leave it too.

## Where the complexity sits

Useful to know before changing something.

- **The same rule is written in several places.** "Who can read this recipe?" appears in several forms, so a change to it has to reach all of them.

## Where to read more

The [README](../README.md#documentation) lists the other guides. To change the code, start with [AGENTS.md](../AGENTS.md).
