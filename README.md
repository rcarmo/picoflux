picoflux
========

**Picoflux is a self-hosted feed reader based on [Miniflux 2](https://github.com/miniflux/v2).**
It uses embedded, pure-Go SQLite, so you can run it without a separate database server.

[Download v0.1.3](https://github.com/rcarmo/picoflux/releases/tag/v0.1.3) for
Linux or macOS (amd64 or arm64), or use the container images below.
In Reeder Classic, Space scrolls the open article before advancing, and
`R` refreshes the current feed or folder without changing the filter.

> [!NOTE]
> This is an unofficial, community-maintained fork. It is **not** affiliated
> with or endorsed by the upstream Miniflux project. For the original,
> PostgreSQL-backed application and its official support, documentation, and
> hosting, please use [Miniflux](https://miniflux.app).

How picoflux differs from Miniflux
----------------------------------

- **Embedded SQLite instead of PostgreSQL.** The storage layer uses the
  pure-Go [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite) driver
  (no CGo, no `libpq`), so there is no database server to install, configure,
  back up, or keep running. Point `DATABASE_URL` at a file path and go.
- **WAL by default.** Connections are opened in WAL mode with a busy timeout
  and foreign-key enforcement, tuned for a single-writer, server-style
  workload.
- **Full-text search via SQLite FTS5 + BM25.** Search is powered by an FTS5
  virtual table with weighted `bm25()` ranking (title weighted above body)
  and a recency boost, maintained automatically by triggers — replacing the
  Postgres `tsvector`/`ts_rank` machinery.
- **SQLite schema migrations.** Picoflux starts from a consolidated baseline
  and tracks subsequent migrations with `PRAGMA user_version`.
- **Pure-Go builds.** Release binaries use `CGO_ENABLED=0`.
- **Reader themes.** Reeder Classic adds a multi-pane layout. The E-ink / Tablet
  theme uses high contrast and adapts article images for e-ink displays.

Picoflux supports Miniflux's REST API, Fever and Google Reader clients, and
many of its integrations. Check the Picoflux upgrade and proxy notes below
for differences in configuration and behaviour.

### Migrating from Miniflux

There is **no automatic migration** from an existing PostgreSQL Miniflux
database to picoflux. picoflux starts a fresh SQLite database; re-import your
feeds via OPML.

### Upgrading an existing Picoflux installation

Back up SQLite before upgrading. If you are upgrading from a version older
than v0.1.0, the upgrade enforces case-insensitive category names within each
account and migrates existing API and Fever tokens to digests. Existing tokens
keep working. If two category names differ only by case, rename one before upgrading. See [SECURITY.md](SECURITY.md)
for the collision check and guidance on protecting older backups and SQLite journals.

Keep the pre-upgrade backup for rollback; don’t run an older binary against
the migrated database.

Installation
------------

### Binary

Download the binary for your platform and verify it against the matching
SHA-256 file from the [v0.1.3 release](https://github.com/rcarmo/picoflux/releases/tag/v0.1.3).
Rename the binary to `picoflux`. Set `DATABASE_URL` to a SQLite file in a
directory writable by the account running Picoflux. The server applies SQLite
migrations at startup. To initialise a database and create an admin:

```bash
chmod +x ./picoflux
DATABASE_URL=./picoflux.db \
CREATE_ADMIN=1 \
ADMIN_USERNAME=admin \
ADMIN_PASSWORD='replace-with-a-strong-password' \
./picoflux
```

### Docker Compose

This example is for a fresh installation. On Linux with a rootful Docker
daemon, create a writable data directory for the Alpine image's UID 65534:

```sh
mkdir -p ./data
sudo chown 65534:65534 ./data
```

Save the following as `compose.yaml`. Set `ADMIN_PASSWORD` in your environment
or Compose `.env` file before running `docker compose up -d`. When upgrading,
keep your existing database mount.

```yaml
services:
  picoflux:
    image: ghcr.io/rcarmo/picoflux:0.1.3
    ports:
      - "127.0.0.1:8080:8080"
    environment:
      DATABASE_URL: /data/picoflux.db
      CREATE_ADMIN: "1"
      ADMIN_USERNAME: admin
      ADMIN_PASSWORD: "${ADMIN_PASSWORD:?Set ADMIN_PASSWORD}"
    volumes:
      - ./data:/data
```

Open <http://127.0.0.1:8080>. Once the admin account exists, remove the
bootstrap settings (`CREATE_ADMIN`, `ADMIN_USERNAME`, and `ADMIN_PASSWORD`)
from subsequent starts. The distroless image is
`ghcr.io/rcarmo/picoflux:0.1.3-distroless`; make sure its non-root user can
write to the mounted data directory if you switch images.

Releases & CI
-------------

The binary and container release workflows run when a version tag such as
`v0.1.3` is pushed:

- **`release.yml`** builds `linux-amd64`, `linux-arm64`, `darwin-amd64`, and
  `darwin-arm64` with the corresponding native Makefile targets, then attaches
  each binary and its SHA-256 checksum to the GitHub release.
- **`docker.yml`** builds each architecture separately and validates the full
  digest matrix before publishing multi-arch images to the GitHub Container
  Registry at `ghcr.io/rcarmo/picoflux`:
    - **Alpine:** `amd64, arm/v6, arm/v7, arm64, riscv64`
    - **Distroless** (`-distroless` tag): `amd64, arm/v7, arm64, riscv64`
- **`tests.yml`** profiles every test package and retains its binary, log, CPU
  profile, heap profile, and cumulative reports even when a job fails. The
  integration target starts isolated local API and feed fixtures on per-run
  ports and databases, with bounded readiness and graceful cleanup.

For local image builds, the `docker-image`, `docker-image-distroless`, and
`docker-images` Make targets pass the selected tag (or `dev` for an untagged
checkout) into the Docker build.

Development
-----------

Use Go 1.27.4 and the Makefile targets in [CONTRIBUTING.md](CONTRIBUTING.md).
`make test` runs the Go suite with race detection, coverage, and CPU and
heap profiling. `make integration-test` uses isolated local fixtures.

The Makefile stores build and dependency caches below the Picoflux temporary
root's `cache/` directory, typically `/tmp/picoflux/cache` on Linux. Run
`PROJECT=picoflux bash scripts/project-tmp.sh paths` to see the paths for
your checkout. If clearing caches, stop active build and test jobs first and
keep installed toolchains, databases, and retained profiles. The next build
will refill any caches you remove.

Features
--------

### Feed Reader

- Supported feed formats: Atom 0.3/1.0, RSS 1.0/2.0, and JSON Feed 1.0/1.1.
- [OPML](https://en.wikipedia.org/wiki/OPML) file import/export and URL import.
- Supports multiple attachments (podcasts, videos, music, and images enclosures).
- Plays videos from YouTube directly inside the reader.
- Organizes articles using categories and bookmarks.
- Share individual articles publicly.
- Fetches website icons (favicons).
- Saves articles to third-party services.
- Provides full-text search (powered by SQLite FTS5 with BM25 ranking).
- Bundles [interface translations](internal/locale/translations) for 23 locales.

### Privacy and Security

- Removes pixel trackers.
- Strips tracking parameters from URLs (e.g., `utm_source`, `utm_medium`, `utm_campaign`, `fbclid`, etc.).
- Retrieves original links when feeds are sourced from FeedBurner.
- Opens external links with attributes `rel="noopener noreferrer" referrerpolicy="no-referrer"` for improved security.
- Implements the HTTP header `Referrer-Policy: no-referrer` to prevent referrer leakage.
- Provides a media proxy to avoid tracking and resolve mixed content warnings when using HTTPS.
- Plays YouTube videos via the privacy-focused domain `youtube-nocookie.com`.
- Supports alternative YouTube video players such as [Invidious](https://invidio.us).
- Blocks external JavaScript to prevent tracking and enhance security.
- Sanitizes external content before rendering it.
- Uses a [Content Security Policy](https://developer.mozilla.org/en-US/docs/Web/HTTP/CSP) and [Trusted Types](https://developer.mozilla.org/en-US/docs/Web/API/Trusted_Types_API) to restrict script execution and HTML insertion.

### Feed Fetch Options

- Configure a user agent and cookies for feeds that require them.
- Disable HTTP/2 for feeds that have trouble with it.
- Use an operator-configured proxy where your network requires one.

Proxy safety and compatibility:

- Per-feed proxy URLs are accepted only when `FETCHER_ALLOW_PRIVATE_NETWORKS=1`.
  This explicit operator opt-in is required because a proxy can resolve and
  route the destination itself, outside Picoflux's DNS policy checks.
- With the default public-network policy, use the operator-configured
  application proxy (`HTTP_CLIENT_PROXY`) or environment proxies instead.
  Private-network exemptions are limited to the proxy selected for the current
  request hop.
- Ordinary public feeds and integrations work with the default policy.
  If an existing feed uses a per-feed proxy, move it to an operator-managed
  proxy to keep private-network access blocked.

### Content Manipulation

- Fetches the original article and extracts only the relevant content using a local Readability parser.
- Allows custom scraper rules based on <abbr title="Cascading Style Sheets">CSS</abbr> selectors.
- Supports custom rewriting rules for content manipulation.
- Provides a regex filter to include or exclude articles based on specific patterns.
- Optionally permits self-signed or invalid certificates (disabled by default).
- Scrapes YouTube's website to retrieve video duration as read time or uses the YouTube API (disabled by default).

### User Interface

- Optimized stylesheet for readability.
- Responsive design that adapts seamlessly to desktop, tablet, and mobile devices.
- Minimalistic and distraction-free user interface.
- No requirement to download an app from Apple App Store or Google Play Store.
- Can be added directly to the home screen for quick access.
- Supports a wide range of keyboard shortcuts for efficient navigation.
- Optional touch gesture support for navigation on mobile devices.
- Custom stylesheets and JavaScript to personalize the user interface to your preferences.
- Themes:
    - Light (Sans-Serif)
    - Light (Serif)
    - Dark (Sans-Serif)
    - Dark (Serif)
    - System (Sans-Serif) – Automatically switches between Dark and Light themes based on system preferences.
    - System (Serif)
    - E-ink / Tablet
    - Reeder Classic

### E-ink / Tablet

Select **E-ink / Tablet** in user settings for a high-contrast layout with
less whitespace. Picoflux converts supported article images to grayscale
with size limits; click an adapted image to switch to the original.

### Reeder Classic

Reeder Classic is a per-user theme for tablet and phone reading. It uses three pane modes selected from the viewport: Full at 1100px and wider, Regular from 700px to 1099px, and Single below 700px. The `…` list and article sheets can force a layout for the current browser; appearance, type, previews and gesture choices stay in local storage on that device.

The server renders complete source, list and article panes. JavaScript swaps panes and preserves history and scroll positions, while normal links and forms continue to work without JavaScript. Swiping changes read or starred state, long-press opens row actions, and pull gestures refresh or navigate. `j`/`k` move between items, `s` stars, `l` saves for later, `a` marks a scope read, `g` fetches Reader View, and `?` lists the remaining Reeder shortcuts. The existing shortcuts remain unchanged in other themes.

Run the browser suite with `make e2e`. It installs the checked-in dependency lock, uses Chromium from `PLAYWRIGHT_BROWSERS_PATH=/ms-playwright`, local fixture feeds, and ports 8095–8096. Install a compatible Chromium headless shell there before running the target; `make e2e` does not download a browser. The target stops its servers on exit and keeps its artefacts below the project temporary root.

### Integrations

- 25+ integrations with third-party services: [Apprise](https://github.com/caronc/apprise), [Betula](https://sr.ht/~bouncepaw/betula/), [Cubox](https://cubox.cc/), [Discord](https://discord.com/), [Espial](https://github.com/jonschoning/espial), [Instapaper](https://www.instapaper.com/), [LinkAce](https://www.linkace.org/), [Linkding](https://github.com/sissbruecker/linkding), [LinkTaco](https://linktaco.com), [LinkWarden](https://linkwarden.app/), [Matrix](https://matrix.org), [Notion](https://www.notion.com/), [Ntfy](https://ntfy.sh/), [Nunux Keeper](https://keeper.nunux.org/), [Pinboard](https://pinboard.in/), [Pushover](https://pushover.net), [RainDrop](https://raindrop.io/), [Readeck](https://readeck.org/en/), [Readwise Reader](https://readwise.io/read), [RssBridge](https://rss-bridge.org/), [Shaarli](https://github.com/shaarli/Shaarli), [Shiori](https://github.com/go-shiori/shiori), [Slack](https://slack.com/), [Telegram](https://telegram.org), [Wallabag](https://www.wallabag.org/), etc.
- Bookmarklet for subscribing to websites directly from any web browser.
- Webhooks for real-time notifications or custom integrations.
- Compatibility with existing mobile applications using the Fever or Google Reader API.
- REST API with client libraries available in [Go](https://github.com/miniflux/v2/tree/main/client) and [Python](https://github.com/miniflux/python-client).

### Authentication

- Local username and password.
- Passkeys ([WebAuthn](https://en.wikipedia.org/wiki/WebAuthn)).
- Google (OAuth2).
- Generic OpenID Connect.
- Reverse-Proxy authentication.

### Technical Stuff

- Written in [Go (Golang)](https://golang.org/).
- Does not use any ORM or any complicated frameworks.
- Uses modern vanilla JavaScript only when necessary.
- All static files are bundled into the application binary using the Go `embed` package.
- Supports the Systemd `sd_notify` protocol for process monitoring.
- Configures HTTPS automatically with Let's Encrypt.
- Allows the use of custom <abbr title="Secure Sockets Layer">SSL</abbr> certificates.
- Supports [HTTP/2](https://en.wikipedia.org/wiki/HTTP/2) when TLS is enabled.
- Updates feeds in the background using an internal scheduler or a traditional cron job.
- Uses native lazy loading for images and iframes.
- Compatible only with modern browsers.
- Adheres to the [Twelve-Factor App](https://12factor.net/) methodology.
- Publishes pre-built binaries and [multi-architecture container images](#releases--ci).
- Includes unit, API integration, and browser tests. See [PERFORMANCE.md](PERFORMANCE.md)
  for measured workloads and their limits.
- Respects/sends Last-Modified, If-Modified-Since, If-None-Match, Cache-Control, Expires and ETags headers, and has a default polling interval of 1h.

Documentation
-------------

See the [Picoflux man page](picoflux.1) for local options and the
[Miniflux documentation](https://miniflux.app/docs/) for shared features.
`DATABASE_URL` takes a SQLite path rather than a PostgreSQL connection
string. The upstream UI documentation does not cover Picoflux's reader themes.

- [Opinionated?](https://miniflux.app/opinionated.html)
- [Features](https://miniflux.app/features.html)
- [Configuration](https://miniflux.app/docs/configuration.html) — note `DATABASE_URL` is a SQLite file path here
- [Command Line Usage](https://miniflux.app/docs/cli.html)
- [User Interface Usage](https://miniflux.app/docs/ui.html)
- [Keyboard Shortcuts](https://miniflux.app/docs/keyboard_shortcuts.html)
- [Integration with External Services](https://miniflux.app/docs/#integrations)
- [Rewrite and Scraper Rules](https://miniflux.app/docs/rules.html)
- [API Reference](https://miniflux.app/docs/api.html)
- [Frequently Asked Questions](https://miniflux.app/faq.html)

Screenshots
-----------

Upstream Miniflux default theme:

![Miniflux default theme](https://miniflux.app/images/overview.png)

Upstream Miniflux dark theme with keyboard navigation:

![Miniflux dark theme](https://miniflux.app/images/item-selection-black-theme.png)

Credits
-------

picoflux stands entirely on the shoulders of Miniflux.

- **Upstream Miniflux** — created by Frédéric Guillot and
  [contributors](https://github.com/miniflux/v2/graphs/contributors).
  All of the feed-reading application is their work.
- **picoflux fork** (SQLite backend, CI/CD) — maintained by Rui Carmo and
  contributors.
- Distributed under the Apache 2.0 License, the same as upstream Miniflux.
