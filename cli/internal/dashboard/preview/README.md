# SPT guided GUI preview

A standalone, light-theme interface prototype for the Storage Performance Tool. It combines the existing dashboard’s explanations and bounded setup with `spt-ui`’s phase navigation, prominent charts, and run-focused organization.

This is a local UI only. It never launches SPT, contacts storage, runs SSH or Docker, reads result folders, or requests credentials. Addresses, checks, metrics, client states, logs, and comparison results are simulated. Exports include `simulated=true` or a `-simulated` filename.

## Start

From the SPT repository root, use Node.js 24 or a compatible newer release and npm.

```sh
cd cli/internal/dashboard/preview
npm ci --ignore-scripts
npm run dev
```

Open **http://127.0.0.1:4173**. The development server binds to loopback. Nothing is published.

```sh
npm run build          # TypeScript check and production assets in dist/
npm run typecheck
npm run format:check
npm test              # Chromium browser checks
```

Browser checks use `/usr/bin/chromium`. Edit `playwright.config.ts` if Chromium is installed elsewhere. Playwright starts the local development server when needed. Test artifacts and screenshots are written under `/tmp`, including `spt-gui-preview-run.png` and `spt-gui-preview-mobile.png`.

## Explore

1. Choose **New run**, then **Quick check**. Sample target settings are filled in; they can be edited.
2. **Verify connection** simulates readiness checks. Continue to the workload step, which offers a name, object count, and object size. Concurrency, custom workloads, cleanup, and safety limits live under **Advanced settings**.
3. Review the configuration, then start the simulation. Approximately 45 wall-clock seconds represent a 60-second workload timeline. Phase timing is illustrative, not an estimate of a real benchmark. A safety limit below 60 simulated seconds stops the run early.
4. Watch Prepare, Write, Verify, Cleanup, and Collect results. Follow the current phase or select a phase to inspect. Charts share zoom and sample inspection. The sample slider supports keyboard inspection. Final phase summaries stay separate from interval samples.
5. Inspect **Clients**, **Logs**, **Files**, and **Configuration**. CSV and JSON downloads contain generated fixtures only. Performance targets are optional browser-local thresholds, scoped to endpoint, bucket, object size, and concurrency.
6. Select **Write & verify baseline** and **Write & verify follow-up** in history, then **Compare runs**. The second example has lower throughput and higher latency. Switch the baseline, phase, metric, or threshold.

## Failure examples

- **Integrity failure:** one object fails readback verification. Successful and corrupt counts are distinct; logs explain the failure.
- **Client stopped reporting:** one client is unavailable. Its values appear as dashes, not zeros; latency history includes gaps.
- **Results incomplete:** workload completion is separate from collecting all result artifacts.
- In setup, use a client name containing `offline` or `unreachable` to simulate failed verification. Correct it and check again to recover. No network checks occur.
- Stop a simulation to retain partial results. Reloading an active simulation records it as stopped, with an explanation. A rerun reuses settings but requires new simulated verification.

History uses the independent `spt-guided-preview-runs-v1` browser-storage key. Clearing browser storage restores the included examples; unavailable browser storage does not block exploration.

## Measurement and comparison rules

All values are presentation fixtures, unsuitable for drawing conclusions about actual storage.

- Counts progress independently in each phase. Preparation and collection have no fabricated operation percentage.
- Missing values remain unavailable and appear as chart gaps. Zero values remain zero.
- Cluster totals and client values are separate. Cluster percentiles use explicit synthetic distribution values, not averages of client percentiles.
- Final throughput is successful operations divided by recorded phase duration. Final latency quantiles are explicit fixtures, not averages of sampled percentiles.
- Mixed operations use an illustrative 60% read / 40% write workload. DELETE uses a simulated seeded dataset; no real deletion is possible. S3 Tables, real API attachment, arbitrary duration workloads, and engine provenance are outside this prototype.
- Comparisons require matching workloads, object counts, sizes, concurrency, client counts, and target settings. Phases align on seconds since phase start.
- Regression flags use a configurable percentage threshold (10% default), a 0.5 ms latency floor, and at least 10 successful operations per phase. They are not significance tests. Corruption remains an integrity failure regardless of performance.

## Structure

- `src/App.tsx`: navigation, persistence, simulation lifecycle.
- `src/components/NewRun.tsx`: guided setup, simulated verification, review, advanced controls.
- `src/components/RunView.tsx`: phases, charts, clients, logs, exports, performance targets.
- `src/components/Runs.tsx`: unified history and comparison selection.
- `src/components/Compare.tsx`: overlays, baseline selection, deltas, exports.
- `src/lib/demo.ts`: typed fixtures, validation, phase models, counts, exports.
- `src/design.ts`, `src/theme.ts`, `src/styles.css`: light palette and responsive layouts.
- `src/components/Chart.tsx`, `src/components/ui.tsx`: adapted from `spt-ui`. Charts use modular Apache ECharts; dialogs and controls use Mantine.

No runtime CDN, font, analytics, or backend requests are required. Assets are bundled locally.
