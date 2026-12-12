# cdlock.dev

The Cloudflare Worker `cdlock-site` (`worker.js`, `wrangler.jsonc`) serves the
allow-listed files in `public/`. `build_examples.py` writes the examples
section of `public/index.html`, the films and the agent files.

## Measurement

cdlock.dev measures visits the same way cilock.dev and testifysec.com do, under
the consent rule all three share (opt-in first in the EU/EEA, the UK,
Switzerland and where the country is unknown). The header of `worker.js` says
what runs where. The browser checker's workflow text and opened files are never
read or sent.

These files are byte-for-byte copies from testifysec/judge. Do not edit them
here. When the judge source changes, copy them again and update
`edge/measurement.sha256`; `node --test site/edge/measurement.test.mjs` (run in
CI) fails when a copy differs from its pin.

| Here | judge source |
| --- | --- |
| `public/marketing/runtime.mjs`, `model.mjs`, `consent.mjs` | `site/website/static/marketing/` (made from `site/marketing/`) |
| `edge/consent.generated.js`, `edge/journey-relay.generated.js` | `jade/factory/edge/git/` |
| `edge/schema.sql` | `subtrees/rookery/site/schema.sql` |

`edge/signals.js`, `edge/beacon.js`, `edge/store.js` and `edge/capture.js` are
JavaScript ports of cilock.dev's `subtrees/rookery/site/functions/` (`_lib/`,
`_middleware.ts`, `cl/e.ts`) for cdlock.dev; `public/measure.js` is cilock.dev's
page script from `subtrees/rookery/site/docusaurus.config.js` without Factors.

When `runtime.mjs` changes its banner `<style>`, the hash in the CSP in
`worker.js` must change with it; the test recomputes it and names the new value.

Bindings: `DB` is the D1 database `cdlock-analytics` (`edge/schema.sql`
applied). `SALESPOT` is a service binding to salespot's `CdlockProducer`
entrypoint, which signs cdlock.dev journey events with salespot's
`SALESPOT_CDLOCK_JOURNEY_KEY`. Until that secret is set salespot answers 503
and `/api/journey` answers 502; pages are not affected.
