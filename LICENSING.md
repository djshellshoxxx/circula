# Licensing

Circula is dual licensed. You may use it under either licence below.

## 1. Open licence: GNU AGPL v3

The open licence is the GNU Affero General Public License, version 3. The full text is in [`LICENSE`](LICENSE).

The grant is recorded as `AGPL-3.0-only` (the licence does not permit later versions). Whether to allow "or any later version" (`AGPL-3.0-or-later`) is an owner decision still open. Until the owner decides, the narrower `-only` grant applies.

Under the AGPL, anyone who runs a modified version that users interact with over a network must offer those users the corresponding source.

## 2. Commercial licence

A commercial licence is available from the copyright holder on request, for use that the AGPL does not suit. Its terms are not published in this repository. Nothing in this repository grants commercial rights.

## 3. Contributions

Contributions are accepted under the open licence (see [`CONTRIBUTING.md`](CONTRIBUTING.md)). Offering the commercial licence also needs contributors to grant the copyright holder the right to relicense their contributions. How that grant is made (a Contributor Licence Agreement or a Developer Certificate of Origin with a separate grant) is an owner decision and is pending. No contributor agreement is in force yet.

## 4. Third-party dependencies

Third-party Go modules keep their own licences. They are not relicensed by this project. To see what is linked into a build:

- `go.mod` and `go.sum` list every module and its pinned version.
- `scripts/licenses.sh` writes `docs/legal/DEPENDENCIES.md`, which lists each module linked into `cmd/circula` with its licence. `scripts/licenses.sh --check` fails on a licence outside `docs/legal/license-allowlist.txt`.
- `scripts/sbom/main.go` writes a CycloneDX software bill of materials for a built binary (the release build attaches one per target).

## Owner decisions

These are open. Nothing here has been decided beyond the direction recorded in [`docs/DECISIONS.md`](docs/DECISIONS.md) (DEC-004, "Owner direction 2026-12-16").

1. `AGPL-3.0-only` or `AGPL-3.0-or-later` for the open licence. Default in this repository: `-only`.
2. Inbound licensing for contributions: CLA, DCO with a separate relicensing grant, or other. Required before the commercial licence is offered on contributed code.
3. Copyright holder name for `LICENSE` and file headers. The name is not yet recorded in this repository.
