# Cookbook

Your family's kitchen on your own site: save recipes, learn techniques, cook whole meals, and follow other cooks you like.

You run Cookbook on your own server. Everything starts private. The people you invite share recipes in cookbooks, and nothing is visible to strangers until you allow it.

## What it does

- **Recipes** with ingredients, steps, photos, tags, scaling, version history and a trash you can restore from. Paste a link to copy one from a recipe website.
- **Cookbooks** you share with people as viewers or editors.
- **Meals:** put recipes in a menu, pick a serving time, and get start times, one cooking screen and one shopping list that everyone on the site shares live.
- **Following:** read what someone else shares on their Cookbook site, kept up to date. Follow everything, a cookbook or a single recipe.
- **Optional:** public browsing and courses. Both are off by default.
- **Your data stays yours:** personal export and import, and full-server backup.

## Try it

You need Docker or Podman with Compose.

```sh
cp cookbook_back-end/.env.example cookbook_back-end/.env
# In .env, set COOKBOOK_PUBLIC_URL=http://localhost:8080 and COOKBOOK_ADMIN_EMAIL to your address
docker compose up --build -d
```

Cookbook is then at <http://localhost:8080>. To sign in the first time, either set up email delivery or [create a passkey without email](docs/self-hosting.md#sign-in-without-email).

[Self-hosting](docs/self-hosting.md) covers a real deployment.

## Documentation

| Read this | To find out |
|---|---|
| [How Cookbook works](docs/how-it-works.md) | What the words mean, and what happens when you save, share or follow. Start here |
| [Self-hosting](docs/self-hosting.md) | How to install, configure and look after a server |
| [Backup and recovery](docs/backup-and-recovery.md) | How to back up a server and restore it |
| [Architecture](docs/architecture.md) | How the code is arranged, and why |
| [Working on Cookbook](AGENTS.md) | Commands, rules and recipes for changing the code, for people and AI tools |

Reference, for changing one particular feature: [publishing](docs/recipe-publication.md), [credits and profiles](docs/creator-profiles.md), [export files](docs/export-format.md).

These documents describe what the app does now. Ideas and planned features are in [issues](https://github.com/Correlander/cookbook/issues).

## License

Copyright Alexander Dean Kurr. All rights reserved. See [LICENSE](LICENSE).
