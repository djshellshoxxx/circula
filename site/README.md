# Circula Static Site & In-Browser WASM Verifier

This directory hosts a dependency-free, strict-CSP static site for Circula's documentation and
client-side WebAssembly protocol verifier (`circula_wasm.wasm`).

## Security Constraints

- Strict Content Security Policy (`default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none';`).
- Zero inline `<script>` elements, zero inline `style=""` attributes, and zero external CDN links.
- All dynamic output is rendered via `textContent` and `createElement` (never `innerHTML`).
- `circula_wasm.wasm` runs with zero host imports over 5 exports (`memory` plus 4 C-ABI functions: `circula_alloc`, `circula_dealloc`, `circula_eval_json`, `circula_last_len`).

## Local Preview & Verification

1. Build the WebAssembly module from `sdk/rust/`:

   ```sh
   cargo build --locked --release --target wasm32-unknown-unknown -p circula-wasm
   node crates/circula-wasm/tests/wasm_node_smoke.mjs
   ```

2. Run the static site verifier tests from the repository root:

   ```sh
   node --test scripts/test_site_verifier.mjs
   ```

3. Copy the compiled module into `site/pkg/`:

   ```sh
   mkdir -p site/pkg
   cp sdk/rust/target/wasm32-unknown-unknown/release/circula_wasm.wasm site/pkg/circula_wasm.wasm
   ```

4. Serve `site/` over HTTP (ES modules and `fetch` require HTTP, not `file://`):

   ```sh
   python3 -m http.server -d site 8000
   ```

   Then open `http://127.0.0.1:8000/` in your browser.

## GitHub Pages Deployment

[`.github/workflows/pages.yml`](../.github/workflows/pages.yml) builds `circula-wasm` on pushes to
`main` (and `workflow_dispatch`), runs the Node.js WASM smoke test, stages
`site/pkg/circula_wasm.wasm`, uploads `site/` (including `.nojekyll`), and deploys via GitHub
Pages.

Repository setting required once: **Settings → Pages → Build and deployment → Source: GitHub
Actions**.
