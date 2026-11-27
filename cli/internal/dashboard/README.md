# SPT Dashboard

A small Go web server with an embedded React dashboard for running a bounded SPT write/verify workload and reviewing its metrics.

## Build

Use Go 1.25.14 or newer, npm, and a Node.js version supported by `frontend/package.json`. CI uses Node.js 22. Run lint and formatting checks before building the frontend.

```sh
cd cli/internal/dashboard/frontend
npm ci
npm run lint
npm run format:check
npm run typecheck
npm test
npm run build
cd ../../../
go test ./internal/dashboard/...
go build .
```

The frontend build writes the self-contained page to `cli/internal/dashboard/server/index.html`, which the Go server embeds at compile time. Rebuild SPT after changing the UI.

## Run

From the SPT CLI:

```sh
spt dashboard
```

This starts the dashboard, prints its local URL, and opens a browser. Keep the terminal open while using the dashboard. Closing the browser leaves the server and any active run running. Ctrl+C stops the server and interrupts an active benchmark.

The dashboard starts its own headless `write-verify` subprocess (`spt run mock` with the mock driver) using the same SPT executable that launched it. Run `spt dashboard --help` for command options. `--config path/to/dashboard.json` selects deployment branding and workload limits; `DASHBOARD_CONFIG` provides the default.

CLI mode reads `.env` from the directory where you launch SPT and from your home directory, with environment variables taking precedence. State is stored under your user configuration directory in `spt/dashboard` (`~/.config/spt/dashboard` on Linux). Results remain in `~/results`.

The server listens only on localhost. `--port` overrides `DASHBOARD_PORT`; the default is 8000. Set the port to `0` to choose a free port automatically:

```sh
spt dashboard --port 9000
```

On a server without a desktop, skip opening the browser:

```sh
spt dashboard --no-browser
```

For SSH access, forward the dashboard port from your local machine:

```sh
ssh -L 8000:127.0.0.1:8000 user@server
```

Run `spt dashboard --no-browser` on the server, then open `http://localhost:8000` in your local browser. If you choose another dashboard port, update the forwarding command to match. If browser opening fails during a local run, use the printed URL.

To choose the browser, set `BROWSER` (the first entry of a colon-separated list is run directly, with the URL as its argument, or in place of `%s`). `--no-browser` takes precedence; without it, `BROWSER=true` also opens nothing.

The server listens on `127.0.0.1:8000` by default. For remote access, use SSH port forwarding and keep the server bound to loopback. SPT's storage target and credentials must be configured on the host; the dashboard does not accept credentials from the browser.

The dashboard enforces bounded workload choices and allows one dashboard-managed run at a time. Run results are stored on the host in SPT's results directory.

**Stop run** on the live dashboard asks SPT to end the run early. It calls `POST /api/runs/{id}/stop` for the run on screen, which sends SPT one interrupt (SIGINT, or Ctrl+Break on Windows), the same signal the dashboard sends on Ctrl+C. SPT then tries to stop the engine test, remove its containers and collect results within its own time limits (about 2 minutes); none of that is guaranteed. The run is recorded as `stopped` (a Ctrl+C shutdown of the dashboard records `interrupted` instead). Stop run never force-kills SPT: if SPT hasn't exited 3 minutes after the request, the page asks you to check the VM. A stop names its run, so a page that is out of date gets `409` instead of stopping a newer run. If the dashboard restarted during the run, it no longer holds the SPT process, so the button is hidden and the run can't be stopped from the UI.

### Saved history and console logs

The dashboard retains the newest live measurements within both a 1,500-sample limit and a 4,000,000-byte JSON limit. It reloads usable saved rows after a restart without duplicating the last measurement. Damaged rows are skipped; malformed or oversized snapshot files are ignored. If a history save fails, measurements remain available in memory and saving is retried on later polls, including polls with no new measurements. History saving is best-effort and depends on the state directory remaining writable.

Each dashboard console log keeps the first 2,000,000 bytes. Output beyond that limit is consumed without being stored, so a full log does not block SPT from finishing. New logs, latest-job state, and per-run outcome records use owner-only file permissions on Unix.

## Monitor an existing SPT run

Use **Connect to active run** to monitor a run started separately with the SPT CLI. Choose its entry machine from the client machines saved under Storage configuration. The dashboard reads the documented SPT `GET /status` and `GET /metrics/json` APIs on port `9999`, refreshes them while attached, and keeps a bounded sample history for the charts. The connection is read only: it does not launch or stop an SPT process. If SPT is not running or its API cannot be reached, the page shows the endpoint error and offers a retry. Disconnect returns the dashboard to its local state.

The entry machine must already be listed in Storage configuration, which limits API requests to the selected SPT hosts. For a local run, use `127.0.0.1` as the client machine; for a remote VM, choose the configured entry host and keep dashboard access on the SSH tunnel.

## Run modes

The Guided/Expert switch in the top bar selects how the workload step is configured:

| Setting | Guided (presets) | Expert (any value in range) |
|---|---|---|
| Objects | 10, 25, 50, 100, 250, 320 | 1–100,000 |
| Object size | 64KiB, 256KiB, 1MiB, 4MiB, 16MiB | 1KiB–1GiB, whole KiB/MiB/GiB |
| Threads | 1, 2 | 1–64 |
| Runtime limit | 60, 120, 300, 600 s | 10–3600 s |
| Total test data | — | at most 100 GiB (objects × size) |

Defaults preserve the reviewed Capstone VM profile. Deployment-specific limits can be overridden with a JSON settings file; the server publishes the effective values in `/api/state` and validates every run request against them. Object sizes must match `<number><KiB|MiB|GiB>` exactly, so a value can never be passed to SPT as an option.

The settings file supports `branding.product_name`, `branding.environment_label`, and a `limits` object. The `limits.guided` object accepts arrays named `object_counts`, `object_sizes`, `threads`, and `max_runtime_seconds`. `limits.expert` accepts `object_count_min`, `object_count_max`, `object_size_bytes_min`, `object_size_bytes_max`, `threads_min`, `threads_max`, `max_runtime_seconds_min`, `max_runtime_seconds_max`, and `max_total_bytes`. Any omitted fields keep their defaults.

## Storage configuration

The app opens on **Configure run**, which has two steps. Workload settings stay locked until the storage step has been verified, and the server refuses to start a run without a passing verification.

- **Client machines**: the machines that generate load, entered as `host` or `user@host` (up to 8; `127.0.0.1` is the dashboard host). They are passed to SPT as `--test-hosts`, and the first one is the entry node. Each remote machine needs Docker and key-based SSH access from the dashboard host; passwords are not supported.
- **S3 endpoint** (optional): overrides the endpoint from `.env`. HTTP and HTTPS URLs are supported; use HTTPS outside a trusted private network. The bucket and access keys always come from `.env`.
- **Verify connection** saves these settings, calls SPT's typed verification API for the client machines, and checks that the endpoint answers HTTP(S) from the dashboard host. The endpoint check proves reachability only, not credentials or bucket access.

Changing the client machines or the endpoint requires verifying again. Verification and runs never overlap, because both start SPT containers on the same ports. Settings and the last job are kept in the dashboard state directory under the user configuration location.

## Storage driver: S3 write + verify or mock

Step 2 of **Configure run** offers two drivers:

- **S3 write + verify** (default) runs SPT's write/verify workload against the configured S3 target. It needs a passing storage verification, including the endpoint check, and the bucket and credentials from `.env`.
- **Mock driver** runs `spt run mock` (SPT's `dummy-mock` storage driver). No S3 endpoint, bucket, or credentials are used or passed to SPT, so only the client machines must pass verification. Use it to check the client machines, the dashboard, and the charts on a VM without touching storage. Mock results describe the mock driver, not storage performance; the UI labels them **Mock driver** everywhere.

`/api/state` reports `target.mock_ready` and `target.mock_reasons` next to the S3 `ready`/`reasons`. `POST /api/runs` accepts `"driver": "mock"`; omitting `driver` keeps the S3 workload, so existing clients are unaffected.

With more than one client machine, the live dashboard also shows a **per-machine** table read from each machine's own `/metrics/json`. These rows are shown next to the fleet totals and are never summed with them.

## Results catalog

**Results catalog** lists every SPT run found under the results root, both dashboard runs and runs started with the SPT CLI. The default root is `~/results`; set `DASHBOARD_RESULTS_ROOT` to scan another directory. The catalog is read only: it never changes, moves, or deletes results.

Search runs by name, label, object size, or endpoint host. Filter by source and status. Open **Details** to see settings, phase results, logs, and available file downloads.

- A folder is a run when it holds SPT's `spt_run_params.json` or a results totals file. Folders are scanned at most 3 levels deep (symlinks and hidden folders are skipped); up to 1,000 runs are listed.
- Malformed or partial folders are listed with what is missing instead of being hidden. A folder without a recorded start time sorts by its modification time.
- Credentials are never read into the catalog. `spt_run_params.json` is decoded through an allow-list of non-secret fields, so access and secret keys are not parsed, stored, or returned.

## Compare runs and regression flags

Select 2–6 runs in the catalog, choose a baseline, and choose **Compare**. The compare view shows:

- overlaid per-phase time series (IOPS, bandwidth, P50 and P99 latency) on a shared "seconds since the phase started" axis;
- a delta table per phase and metric against the baseline;
- a flag per delta: **Regressed**, **Improved**, **Within threshold**, **Insufficient data**, **No data**, or **Not comparable**.

The flag rule is a **threshold check, not statistical significance**. A metric is flagged when it is worse than the baseline by more than the threshold (default 10%). Latency changes under the latency floor (default 500 µs) and phases with fewer operations than the minimum (default 10) are not flagged. Any corrupt object is always flagged, and more failed operations than the baseline is flagged as a regression. Runs whose settings differ from the baseline (workload, object size, object count, threads, client machine count, or S3 driver) are marked **Not comparable**, and the difference is listed. One run per side cannot show variance, so repeat runs before drawing conclusions.

The three numbers can be changed in the compare view for one comparison, or as deployment defaults in the settings file:

```json
{ "compare": { "threshold_pct": 10, "latency_floor_us": 500, "min_ops": 10 } }
```

## Ask

**Ask** is an experimental chat for questions about metrics and recorded runs. It is **off** unless the dashboard starts with `--ask` or `DASHBOARD_ASK=1` (`true`, `yes`, and `on` also work). An explicit `--ask=false` wins over the environment variable. While it is off, `GET /api/ask` returns only `{"enabled": false}`, and `POST /api/ask` returns 403. When it is on, it shares the Help **?** button as an **Ask** tab rather than adding a second corner button.

```sh
spt dashboard --no-browser --ask
```

It It answers questions about metrics, past runs, live samples, comparisons, rankings, and trends. A configured model only rewrites the wording into a canonical question; the server computes every number. The chat shows that wording as "Interpreted as" and says which provider interpreted it. Missing measurements stay missing.

With no usable key, Ask still answers from recorded runs. The status chip says **Local analysis**. It does not say glossary. Provider setup and failover notes stay in a collapsed detail, not in the answer. Definitions such as “what does p99 mean” still explain the metric.

Ask will compute a few comparisons from recorded phase totals. It will not answer every question.

| Question | What is computed | What is refused |
|---|---|---|
| Biggest regression versus a named run | Largest worse change on comparable runs only | A cause, or a run whose threads, size, count, hosts, workload, or driver differ |
| Throughput versus P99 versus a named run | Whether a higher recorded throughput sits with a higher recorded P99 | A pooled percentile, or a causal tradeoff |
| Thread scaling | Median per thread count where only the thread count differs | A saturation curve or a hardware limit |
| P99/P50 for a run | That run's two recorded percentiles | Combining runs into one tail |
| Failure fraction | Failed / (successful + failed) when both counts exist | Treating a missing phase as zero |
| Median and IQR versus a named run | Spread of at least four comparable run-level values | A pooled latency percentile |
| Verify coverage | Missing verify phases among workloads that include verify | Using the whole catalog, including mock runs, as the denominator |

Per-client series, ETAs, HTTP logs, and hardware or version causes are named and not replaced with a fleet total. A thread count or object size that no run uses, including 10000 threads or 1TiB, is reported as no match. An average that mixes mock and S3 runs says so. The chip and the collapsed provider note are the only places a missing key is mentioned.

### One provider (existing settings)

These four variables still select a single provider. They do not copy one key onto a second provider, and they do not fail over.

| Variable | Purpose |
|---|---|
| `SPITFIRE_ASK_PROVIDER` | `openrouter`, `nim` (`nvidia` is accepted), or `openai-compatible` |
| `SPITFIRE_ASK_API_KEY` | Bearer token for that one provider. Server only. Never sent to the browser or written into logs. |
| `SPITFIRE_ASK_MODEL` | Model id. Required when a key is set. |
| `SPITFIRE_ASK_BASE_URL` | Optional `/v1` root. Required for `openai-compatible`. |

`openai-compatible` stays single-provider. It is not part of the OpenRouter / NIM failover pair.

### OpenRouter and NVIDIA NIM together

Set each provider's own key and its own model. A key is sent only to that provider's base URL.

| Variable | Purpose |
|---|---|
| `SPITFIRE_ASK_OPENROUTER_API_KEY` | OpenRouter bearer token. Wins over `SPITFIRE_ASK_API_KEY` for OpenRouter. |
| `SPITFIRE_ASK_OPENROUTER_MODEL` | OpenRouter model id. Required before that key is used. |
| `SPITFIRE_ASK_OPENROUTER_BASE_URL` | Optional. Default `https://openrouter.ai/api/v1`. |
| `SPITFIRE_ASK_NIM_API_KEY` | NVIDIA NIM bearer token. Wins over `SPITFIRE_ASK_API_KEY` for NIM. |
| `SPITFIRE_ASK_NIM_MODEL` | NIM model id. Required before that key is used. |
| `SPITFIRE_ASK_NIM_BASE_URL` | Optional. Default `https://integrate.api.nvidia.com/v1`. |
| `SPITFIRE_ASK_PRIMARY` | `openrouter` or `nim`. Tried first. The other is the only failover. |
| `SPITFIRE_ASK_ENV_FILE` | Optional path to a mode `0600` file of `SPITFIRE_ASK_*` lines. Process environment wins. A symlink or a file other users can read is ignored. |

Primary when `SPITFIRE_ASK_PRIMARY` is unset:

1. The legacy `SPITFIRE_ASK_PROVIDER`, when it is `openrouter` or `nim` and that provider has a key and model.
2. Otherwise OpenRouter, when both providers are configured.

A legacy key is applied only to the provider named by `SPITFIRE_ASK_PROVIDER`. It is not reused as the other provider's credential.

Ask tries the primary once (a single HTTP retry on 429 or 5xx, then one JSON-mode retry when the provider rejects tool or JSON formatting). If that attempt times out, cannot connect, returns 401, 403, 404, 429, or 5xx, or the rewrite is not a usable question, Ask tries the other provider once under the same limits. The whole question still ends within about 11 seconds. It does not keep retrying.

If the fallback interprets the question, the reply says so and still uses server-computed numbers. If both fail, the reply is the offline glossary or a clarification. It does not invent a number and it does not claim a model wrote the answer.

Defaults when a base URL is omitted, checked against the provider docs on 2026-11-05:

- OpenRouter: `https://openrouter.ai/api/v1`, `Authorization: Bearer`, `POST /chat/completions`. Optional `X-OpenRouter-Title: SPiTfire`.
- NVIDIA NIM API catalog: `https://integrate.api.nvidia.com/v1`, `Authorization: Bearer`, `POST /chat/completions`.

Free model ids change. Examples that were listed then:

- OpenRouter (`:free` variants and the free router): `nvidia/nemotron-3-ultra-550b-a55b:free`, `nvidia/nemotron-3.5-lightning:free`, `google/gemma-4-31b-it:free`, `openrouter/free`.
- NVIDIA NIM catalog (free trial, rate limited; endpoints can be deprecated): `nvidia/nemotron-3-ultra-550b-a55b`, `nvidia/nemotron-3.5-lightning-30b-a3b`, `nvidia/nemotron-3.5-bolt-e4b`, `openai/gpt-oss-20b`.

Secret-free shape. Leave the keys empty until they are stored in the mode `0600` file. Do not put real keys in the shell history.

```sh
export SPITFIRE_ASK_ENV_FILE="$HOME/.config/spt/dashboard/ask.env"
export SPITFIRE_ASK_PRIMARY=openrouter
export SPITFIRE_ASK_OPENROUTER_MODEL=openrouter/free
export SPITFIRE_ASK_NIM_MODEL=nvidia/nemotron-3.5-bolt-e4b
spt dashboard --ask
```

`GET /api/ask` reports `provider`, `model`, `fallback_provider`, and `fallback_model`. It does not return keys and it does not call a provider.

## Run logs

The live dashboard has a collapsed **Errors and logs** panel, and catalog **Details** shows a run's logs. Both filter by level (All, WARN+, ERROR), show at most the last 200 matching lines (up to 2,000 via the API), and name the files they read. While a run is active the live view shows the dashboard-captured console output; afterwards it reads SPT's `*.messages.log` and `*.errors.log` from the results folder. Values that look like credentials are redacted before they leave the server.

## Help assistant

The **?** button in the bottom-right corner opens a Help panel. Type a question in your own words; the panel shows up to three matching questions from a prewritten bank under **Did you mean?**, and picking one shows its prewritten answer and the README section it comes from. If nothing matches closely enough, **Browse all questions** lists the whole bank. When Ask is also enabled, Help and Ask share that one button; the panel then has **Help** and **Ask** tabs, and a question that does not match the bank can be sent to Ask with **Ask about your runs**. Matching itself is unchanged.

Matching runs entirely in the browser and sends nothing to the server. It isn't a language model: each question and its alternate phrasings become TF-IDF vectors over words, word pairs and character trigrams (after stopword removal, light stemming and a small synonym list), and the panel shows entries whose cosine similarity to the typed question is at least the threshold. It matches wording, not meaning, so a question with none of the bank's words won't be found.

To add or change an entry, edit `frontend/src/help/faq.ts` (keep answers in step with this README), add one or two held-out phrasings for it to `frontend/src/help/faq.eval.ts`, run `npm test`, and rebuild `server/index.html`. The tests require at least 90% of held-out questions to get the right suggestion and off-topic questions to get none. If they fail after a change, recalibrate `HELP_THRESHOLD` as described next to it.

## HTTP API

All endpoints answer only on loopback with a loopback `Host` header; any other host gets `403`.

| Method and path | Purpose |
|---|---|
| `GET /api/state` | Dashboard state, limits, target readiness (S3 and mock), job, live metrics |
| `POST /api/storage/verify` | Save and verify client machines and the optional endpoint |
| `POST /api/runs` | Start a run; body is the workload options plus optional `"driver": "mock"` |
| `POST /api/runs/{id}/stop` | Gracefully stop the active dashboard run `{id}` (`409` if it is not the run in progress) |
| `GET /api/runs`, `GET /api/runs/{id}`, `GET /api/runs/{id}/csv` | Dashboard run history and CSV export |
| `GET /api/runs/{id}/log?level=all\|warn\|error&tail=N&source=console\|results` | Logs for a dashboard run |
| `POST /api/attach`, `DELETE /api/attach` | Read-only monitoring of a CLI run |
| `GET /api/catalog?q=&source=&workload=&status=` | Results catalog |
| `GET /api/ask` | Whether Ask is on, and whether it uses a model or local analysis. Never returns an API key. |
| `POST /api/ask` | `{"question":"..."}`. Returns server-computed numbers with provenance. 403 while Ask is off. |
| `GET /api/catalog/run?id=` | One catalog run |
| `GET /api/catalog/compare?id=A&id=B[&id=…]&baseline=A&threshold_pct=&latency_floor_us=&min_ops=` | Compare 2–6 runs |
| `GET /api/catalog/log?id=&level=&tail=` | Engine logs for a catalog run |

`GET /api/catalog/artifacts?id=` lists files available for a run, and `GET /api/catalog/artifact?id=&file=` downloads a file.

Catalog IDs are paths relative to the results root, for example `cli-baseline/base-20261020.100000.000`; URL-encode the `/`.

## Tests

```sh
cd cli
go test -race ./internal/dashboard/...
cd internal/dashboard/frontend
npm run typecheck && npm test
```

The Go tests use fixture result folders under `server/testdata/catalog/results` (baseline, regressed, corrupt, partial, malformed, different-thread runs) and a fake SPT executable for the mock driver, so they need neither S3 nor Docker. The Vitest suite covers the catalog/compare helpers, driver readiness, and the catalog, compare, and log components.
