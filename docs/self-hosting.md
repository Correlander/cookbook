# Self-hosting

How to install Cookbook on a server and look after it. The examples use `docker compose`; `podman compose` works the same way.

## Install

1. Copy `cookbook_back-end/.env.example` to `cookbook_back-end/.env`.
2. Set `COOKBOOK_PUBLIC_URL` to the address people will use, such as `https://cookbook.example.com`. It must be HTTPS, except on `localhost`.
3. Set `COOKBOOK_ADMIN_EMAIL` to your address. This creates the first administrator, and only works while the server has no accounts.
4. Run `docker compose up --build -d`.
5. Point an HTTPS reverse proxy at `127.0.0.1:8080`. It must pass the original `Host` header through, because the app refuses changes whose host doesn't match its public address, and add the visitor's address to `X-Forwarded-For`.
6. Sign in. If you haven't set up email, follow [Sign in without email](#sign-in-without-email).
7. Clear `COOKBOOK_ADMIN_EMAIL`, then [claim instance ownership](#instance-ownership).

Compose runs two containers. `frontend` is Caddy: it serves the built pages and passes `/api` requests on. `cookbook` is the Go program. Only Caddy is reachable, and only from the same machine, which is why you need a reverse proxy.

Everything worth keeping is in the `cookbook-data` volume: the database and `media/`. `docker compose down` keeps it. [Back it up](backup-and-recovery.md) before updating.

## Settings

These go in `cookbook_back-end/.env` and take effect on restart.

| Setting | Default | What it does |
|---|---|---|
| `COOKBOOK_PUBLIC_URL` | required | The address people use |
| `COOKBOOK_ADMIN_EMAIL`, `COOKBOOK_ADMIN_NAME` | none | First administrator, created only on a server with no accounts |
| `COOKBOOK_REGISTRATION` | `invite_only` | `invite_only`, `open` or `disabled`. Everyone with an account can read every recipe, so with `open` that is anyone who signs up. Used on first start only; change it in the app afterwards |
| `COOKBOOK_SMTP_HOST`, `COOKBOOK_SMTP_FROM` | none | Mail server as `host:port`, and the sender. The connection is always encrypted |
| `COOKBOOK_SMTP_USERNAME`, `COOKBOOK_SMTP_PASSWORD` | none | Mail login, if the server needs one. Set both or neither |
| `COOKBOOK_SMTP_TLS_MODE` | by port | `implicit` encrypts from the start, `starttls` upgrades the connection. Blank means `implicit` on port 465 and `starttls` elsewhere |
| `COOKBOOK_EMAIL_COMMAND` | none | A program that sends the mail, instead of SMTP |
| `COOKBOOK_TRASH_RETENTION_DAYS` | `30` | Days before trashed recipes are deleted for good. `0` keeps them |
| `COOKBOOK_TRUSTED_PROXIES` | none | Address ranges (CIDR) of proxies whose `X-Forwarded-For` header is believed. Only list proxies you control |
| `COOKBOOK_RP_ID` | host of the public URL | Passkey domain. Rarely needed |
| `COOKBOOK_RP_ORIGIN` | the public URL | Passkey origin. Must match the public URL |
| `COOKBOOK_ADDR` | `127.0.0.1:8000` | Where the Go program listens. Compose sets this |
| `COOKBOOK_DATABASE` | `cookbook.db` | Database file. Its folder must exist. Compose sets this |
| `COOKBOOK_MEDIA_DIR` | `media` beside the database | Photos. Compose sets this |

Everything else is changed in the app under instance settings: public browsing, private links to recipes, showing recipes on other websites, registration, courses, site name, colors, the signed-out home page, and how long version history and the audit log are kept (365 days by default). Public browsing is off by default. Turning it on while public recipes or cookbooks already exist asks for a second confirmation.

### Sending email with your own program

`COOKBOOK_EMAIL_COMMAND` names an executable, which must exist inside the container. It gets one JSON object on standard input and must exit with status 0 within 30 seconds:

```json
{"to":"person@example.com","subject":"Your Cookbook sign-in link","text":"…","sign_in_url":"https://cookbook.example.com/auth/confirm?token=…"}
```

The link signs someone in, so don't log it.

## Accounts and sign-in

People sign in with an emailed one-time link or a passkey. There are no passwords. Without email, links are unavailable and everything else works, except that cookbook and account **invitations need email**, because the invited person proves their address by opening a sign-in link. An invitation is tied to one address and lasts seven days.

Sign-in attempts are limited per address and per visitor. `.env.example` already trusts private addresses, so each visitor gets their own limit as long as your reverse proxy sends `X-Forwarded-For`, which must end with the visitor's address. Without that header, or with `COOKBOOK_TRUSTED_PROXIES` blank, all visitors share one limit, and one of them can use it up for everyone. If your proxy sits behind another service with public addresses, such as a CDN, add its ranges too.

The page can't say that an email wasn't sent, because that would tell strangers which addresses have an account. One address gets at most five links an hour. If a sign-in email can't be sent, the server's log says why: `docker compose logs cookbook`.

Sensitive actions, such as adding a passkey, changing administrators or settings, and transferring a recipe, need a sign-in from the last ten minutes.

### Operator commands

These work on the database directly. **Stop the server first**; the commands refuse to run otherwise. They need Linux. Changes ask you to type a confirmation.

```sh
docker compose stop cookbook
docker compose run --rm --no-deps cookbook instance <command>
docker compose up -d cookbook
```

| Command | What it does |
|---|---|
| `account lookup --email <address>` | Prints an account's ID |
| `account create --email <address> --display-name "<name>"` | Adds an ordinary account. The server must already have one |
| `passkey-enrollment issue --account-id <id>` | Prints a one-time code for creating a first passkey. It lasts 15 minutes |
| `passkey-enrollment revoke --account-id <id>` | Cancels an unused code |
| `owner claim --account-id <id>` | Names the first instance owner |
| `owner recover --account-id <id> --reason "<why>"` | Replaces the instance owner if the account is lost |

### Sign in without email

For the first administrator, or for adding a family member on a server without email (run `account create` first for them):

1. Stop the server.
2. Run `account lookup` to get the account ID.
3. Run `passkey-enrollment issue` with that ID, and keep the code it prints.
4. Start the server, open `/auth/enroll`, and enter the code within 15 minutes.
5. Sign in with the new passkey.

### Instance ownership

An **administrator** manages people and settings. The **instance owner** also decides who is an administrator. Neither can change other people's recipes.

A new server has no owner until you run `owner claim`. Until then, administrators have those powers. An owner can hand over to someone else in the app. `owner recover` is for when that isn't possible; it is recorded in the audit log and doesn't sign you in as anyone.

## Other ways to host the pages

The pages are plain files, so any static host can serve them if it also sends `/api/*` and `/healthz` to the Go program on the same address. There is a [template for Cloudflare](../deploy/cloudflare/README.md).
