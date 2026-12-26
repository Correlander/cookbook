# Hosting the pages on Cloudflare

Optional. `worker.js.template` serves the built pages from Workers Static Assets and passes `/api/*` and `/healthz` to the Go program. It is a starting point: nothing in this repository creates Cloudflare resources.

1. Build the pages with `npm ci && npm run build` in `coobook_front-end/`. This also writes `dist/_headers`, which gives each page its content security policy. Don't edit it by hand.
2. Set `GO_API_ORIGIN_HOST` to the Go program's hostname. It must be in the same Cloudflare zone, or a CNAME in it.
3. Use these asset settings. `html_handling` must be `none`, or Cloudflare redirects `.html` addresses before their headers apply ([reference](https://developers.cloudflare.com/workers/static-assets/routing/advanced/html-handling/)). Leave the single-page-app fallback off.

```toml
[assets]
directory = "./dist"
binding = "ASSETS"
html_handling = "none"
```

Keep the page list in the template in step with `coobook_front-end/scripts/static-routes.mjs`.

The template doesn't put recipe data in public recipe pages, as Caddy does. Recipe links still open, but other recipe apps can't import from them.
