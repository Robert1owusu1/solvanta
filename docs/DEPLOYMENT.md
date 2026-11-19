# Deploying SOLVANTA

The plan is to put the **web app** into production first and keep improving the
Android app against the same backend. Both are built from the one Flutter
codebase in this repository and talk to the same API and database, so a fix to
the backend reaches both.

```
 Browser ──► web app (build/web, Firebase Hosting) ─┐
                                                    ├──► Go API (backend/) ──► PostgreSQL
 Android ──► app (APK / Play Store / App Distribution)┘
```

The web app is published to **Firebase Hosting**, project `solvedu-36af6`
(`firebase.json` / `.firebaserc`). Firebase serves static files only: the Go
API and PostgreSQL are not Firebase services and run elsewhere — currently
Render for the API. Everything below also works with any other provider.

## 1. Database: PostgreSQL

- PostgreSQL. Developed and tested on version 18; use 18 in production to match.
- Create an empty database and a user for it that may create schemas.
  **Nothing else.** The API is required to run on PostgreSQL in production
  (it refuses to start without `POSTGRES_DSN`).
- Every school has its own schema (`school_<id>`), listed in `public.tenants`.
  At boot the API applies each file in `backend/migrations/` that a school's
  `schema_migrations` table doesn't list yet, in filename order, one
  transaction per file — so upgrades need no manual step. A new school (the
  super admin's `POST /api/schools`) gets its schema and migrations on
  creation.
- Back it up. Marks, attendance and fees live here. Back up the whole
  database nightly (`pg_dump -Fc`), and one school on its own when needed —
  each school is one schema:

  ```sh
  # one school (schema school_<id>, lower case, - becomes _)
  pg_dump -Fc -n school_sch_002 "$POSTGRES_DSN" > sch-002.dump
  # restore it (into a database where that schema doesn't exist yet)
  pg_restore -d "$POSTGRES_DSN" sch-002.dump
  ```

  The school's sign-in emails live in `public.user_directory` and its
  registration in `public.tenants`; a restored school needs its row in
  `public.tenants`, and the API fills the email directory at its next boot.
  The super admin can also download a school's data as JSON
  (`GET /api/schools/<id>/export`, or **Schools → Export** in the app).
- Connections: each school in use holds a pool of up to 4 connections,
  closed after 10 idle minutes. Size the database's `max_connections` for
  4 × the schools active at once (plus a few), or put PgBouncer in front.
- **Never** point `TEST_POSTGRES_DSN` (the test suite) at this database. The
  tests empty every table.

## 2. Backend API

Build the container from `backend/Dockerfile`, or a binary with
`cd backend && go build -o solvanta-api ./cmd/server`.

Set the environment from [`deploy/production.env.example`](../deploy/production.env.example):

| Setting | Why it matters |
|---|---|
| `ENV=production` | Requires `SECRET`, turns on HSTS and quiet logging, and keeps demo seeding off. |
| `SECRET` | Signs sign-in tokens. Generate with `openssl rand -hex 32`. Changing it signs everyone out. |
| `POSTGRES_DSN` | Without it the API runs **in memory and loses everything on restart**. |
| `ALLOWED_ORIGINS` | The web app's exact address (e.g. `https://portal.yourschool.com`). Without it the browser blocks every request. |
| `ADDR=:8080` | The default listens on loopback only, which a proxy or container cannot reach. |
| `TRUSTED_PROXIES` | Your host's proxy range, so each visitor's real IP reaches the login throttle. |
| `SEED` | Leave unset. It creates demo accounts with public passwords. |

At boot the log states the store, the environment and which OCR engine is
active, e.g. `listening on :8080 (env=production)`. Check it on every deploy.

Health check: `GET /health` returns `{"status":"ok"}` while the process is up,
with storage errors reported alongside rather than as "down".

## 3. Web app (Firebase Hosting)

The site is the static output of `build/web`; Firebase serves it from project
`solvedu-36af6` (`firebase.json`, `.firebaserc`).

```sh
scripts/build-web.sh https://solvedu.onrender.com
firebase login                       # once per machine
firebase use solvedu-36af6
firebase deploy --only hosting
```

Published at:

- <https://solvedu-36af6.web.app>
- <https://solvedu-36af6.firebaseapp.com>

- `firebase.json` serves `build/web`, rewrites every path to `index.html`, and
  sends `no-cache` for `index.html`, `config.json` and the Flutter service
  worker, so a new release is picked up without a stale shell.
- The API address lives in `build/web/config.json` (`{"api": "…"}`), which the
  app reads at startup. Change the address by editing that file — no rebuild.
  `{"api": ":8080"}` means the API on the same host as the page, on port 8080.
- Without `config.json` the app runs as an offline demo in each visitor's
  browser, which is why the script refuses to build without an address.
- The app uses `#/` links, so Hash routing works without the rewrite. For a
  sub-path run with `BASE_HREF=/portal/`.
- Serve it over HTTPS. Browsers block an HTTPS page from calling an HTTP API.
- A preview deploy (no effect on the live site): `firebase hosting:channel:deploy staging`.

### Publishing from CI

`ci.yml`'s `build-web` job runs on `main` after both check jobs pass, uploads
the bundle as an artifact, and deploys it to the live channel when the
repository secret **`FIREBASE_SERVICE_ACCOUNT_SOLVEDU_36AF6`** exists. Without
the secret the job still builds and uploads the bundle and skips only the
deploy, so forks stay green. To provision it:

```sh
gcloud iam service-accounts create firebase-hosting \
  --display-name "GitHub Firebase Hosting"
gcloud projects add-iam-policy-binding solvedu-36af6 \
  --member="serviceAccount:firebase-hosting@solvedu-36af6.iam.gserviceaccount.com" \
  --role="roles/firebasehosting.admin"
gcloud iam service-accounts keys create key.json \
  --iam-account=firebase-hosting@solvedu-36af6.iam.gserviceaccount.com
# paste key.json as the secret value, then delete the file
```

The Android app is **not** published by Hosting — see §4.

### Same site or separate?

- **API on its own address** (`api.yourschool.com`): set `ALLOWED_ORIGINS` to
  the web app's address.
- **One address with a proxy** (`yourschool.com` for the site, the API behind
  the same host): build with that same address. Then the browser makes no
  cross-site calls, and `ALLOWED_ORIGINS` can stay empty.

## 4. Android app

Build against the same API:

```sh
flutter build apk --release --dart-define=SOLVANTA_API=https://solvedu.onrender.com
```

Firebase Hosting cannot serve an installable app. For testers, publish the APK
with **Firebase App Distribution** (project `solvedu-36af6`, Android app
`com.solvanta.app`):

```sh
firebase appdistribution:distribute \
  build/app/outputs/flutter-apk/app-release.apk \
  --app 1:798998154164:android:46f652a5f3dde466bdc0e1 \
  --groups testers --release-notes "What changed"
```

`android/app/google-services.json` and the Google-services Gradle plugin give
the app Analytics and, when `FCM_SERVER_KEY` is set on the API, push — they do
not publish or host it.

Release builds are currently signed with the **debug key**
(`android/app/build.gradle.kts`). That is fine for App Distribution testing, but
the Play Store needs a private upload key set up first. Never commit that key:
`.gitignore` already excludes `*.key` and `*.pem`.

The app works offline and syncs when it reaches the API. The web app does the
same, but browser storage is small (about 5 MB), so photos queued for upload
while offline fill it quickly. Use the Android app for photographing scripts.

## 5. Before each deploy

```sh
scripts/check.sh                                  # analyze + all tests
TEST_POSTGRES_DSN=postgres://…/throwaway scripts/check.sh   # + PostgreSQL tests
```

CI (`.github/workflows/ci.yml`) runs the same checks, including PostgreSQL, on
every push to `main`.

## Known limits to plan around

- **OCR keys:** none are installed, so OCR uses the mock engine until
  `MATHPIX_*` / `GOOGLE_VISION_API_KEY` are set. Read the privacy notes in
  `backend/README.md` first.
- **One API instance:** the login throttle and signed-out tokens are kept in
  memory, so run a single API instance (restarts are fine). Running several
  behind a load balancer needs those moved into the database first.
