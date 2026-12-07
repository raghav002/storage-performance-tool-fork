# SPT dashboard frontend

React UI using Mantine, Tailwind CSS, Apache ECharts, and TanStack Query. The production output is a single `../server/index.html`, embedded by the shared Go server.

## Build

From the repository root:

```sh
cd cli/internal/dashboard/frontend
npm ci
npm run build
```

The build checks TypeScript, bundles React and CSS locally, then embeds the bundles into `../server/index.html`. There are no runtime CDN dependencies. Commit the source and the generated `../server/index.html` together; CI fails if they differ.

## Run with the backend

Rebuild the Go executable after updating the HTML, because `go:embed` captures it at build time:

```sh
cd cli
go run . dashboard
```

Open `http://127.0.0.1:8000` directly or through an SSH tunnel. See `../README.md` for server setup.

For source development, `npm run dev` uses Vite on port 5173 and proxies reads to the backend on port 8000. **Live run submission requires the production Go server origin**; its same-origin check intentionally rejects cross-port requests. Use the built dashboard at port 8000 for actual runs.

## Code structure

`src/App.tsx` chooses which screen and run to show. It uses React state to switch screens, and TanStack Router has not been added. The `pages/` folder contains screens and their own components, while `components/` contains UI used by several screens. Its `layout/` folder contains the sidebar, header, and footer.

The `api/` folder contains server requests and TanStack Query code, while shared chart settings live in `charts/echarts.ts`. The main `types.ts` file describes shared data, and `pages/types.ts` lists screen names. These folders and files are under `src/`.

## Theme

The theme is split into four files, with `theme/index.ts` putting it together and `theme/tokens.ts` storing shared colors and values. `theme/components.ts` sets how Mantine components look, while `theme/cssVariables.ts` makes theme values available to CSS.

## Styling

Use Mantine for buttons, inputs, tables, and their appearance. Use Tailwind for layout, spacing, and custom containers. Reuse shared theme values when they fit, and use regular Tailwind classes when they match the value you need. Keep custom `rem` values when needed, and use CSS modules only when Tailwind cannot handle the styling cleanly.

Mantine provides the base styles, so Tailwind Preflight is turned off. `styles.css` connects Tailwind to the theme, and it reduces animation when the user requests it.

## Checks

Run `npm run lint`, `npm run format:check`, and `npm run typecheck` to check the code. Run `npm test` for tests and `npm run build` to build the dashboard. Use `npm run format` to fix formatting. Run these commands from the frontend folder, and commit UI changes together with the rebuilt `../server/index.html`.

## Manual browser workflows

Playwright runs the real Mantine UI in Chromium with per-test API responses. The
suite covers configuration and verification, Guided and Expert review/submission,
request failures, polling recovery, reload, and stop confirmation. It checks the
HTTP request bodies and visible results together. It does not launch Go, SPT,
Docker, SSH, or S3, including when the UI selects the mock workload. Live runtime
and storage testing are separate checks.

Use a Node version supported by `package.json` (Node 22.22.2 or newer in the 22.x
line is supported), npm, and Make. From the repository root:

```sh
make -C cli setup-dashboard-browser
make -C cli test-dashboard-browser
```

Setup installs the locked npm dependencies and Playwright's Chromium. On Linux,
if Chromium reports missing system libraries, install them separately with
`npx playwright install-deps chromium` from this frontend directory (administrator
access may be required). The test target never installs system packages.

The runner owns a fresh Vite server on `127.0.0.1:4173` and refuses to reuse an
occupied port. Its Vite configuration has no backend proxy. Each browser context
intercepts API traffic, rejects unknown API routes and external requests, and
blocks service workers. Fixtures and browser storage are isolated per test.
No dashboard server, lab credentials, or running benchmark is needed.

```sh
# From the repository root: repeat without automatic retries.
make -C cli test-dashboard-browser PLAYWRIGHT_ARGS="--repeat-each=3"

# From this frontend directory: run a single workflow or watch the browser.
npm run test:browser -- browser/run-workflow.browser.ts
npm run test:browser -- --headed
npx playwright show-report
```

Failures retain a trace and screenshot in `test-results/`; the HTML report is
in `playwright-report/`. Both directories are ignored by Git. A new run replaces
the previous report. Tests use observable UI/request changes rather than fixed
sleeps, with two workers and zero retries by default. A compatible locally
installed Chromium can be selected using
`PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH=/absolute/path/to/chromium`; the pinned
Playwright browser is the default.

These targets are opt-in, outside GitHub CI and the ordinary `npm test`, Go test,
and Make CI targets. Browser test files use `*.browser.ts` so Vitest does not
discover them. `npm run typecheck:browser` checks their TypeScript separately;
lint and formatting checks include them. Playwright passes are not Go statement
coverage and do not increase the backend coverage percentage.

## Data and controls

- GET `/api/state`, refreshed every two seconds; a visible error identifies stale state and disables run submission. It also carries `limits`, the values each run mode accepts.
- POST `/api/runs`, after review, with a run `mode` (`guided` or `expert`) plus four options: object count, object size, threads, and runtime limit.
- Guided mode offers the preset choices; Expert mode accepts any values inside the server's ranges. `src/utils/validation.ts` mirrors the server's rules for inline feedback only — the server validates every request again.
- Final phase averages remain separate from genuine interval history.
- Shared chart window offers fit, zoom, minute/hour/day presets, pan, latest following, synchronized inspection, and exact visible-window CSV export.
- Zero measurements remain zero. Unreported values remain unavailable. No sample values appear as live results.
- Performance limits retain the old browser-storage key, scoped by target/bucket/object size/threads.
- Full measurements remain available in expandable SPT details and exports.
