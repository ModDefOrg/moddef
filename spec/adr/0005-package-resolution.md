# ADR-0005: Package URI resolution, registry, and lockfile

- Status: Accepted
- Date: 2026-06-04

## Context

§19 defines import URIs, aliases, conflict rules, and a package manifest
(§19.4), plus `Import.checksum_sha256`. It does not define how a URI resolves to
bytes: resolution order, on-disk cache, a registry protocol, or a lockfile for
reproducible builds.

## Decision

### URI grammar
- Official: `moddef:stdlib:<name>:<semver>` (e.g. `moddef:stdlib:measurands:1.0.0`).
- Vendor: `vendor:<org>:<name>:<version>` (e.g. `vendor:acme:meters:1.2.0`).
- Local: relative filesystem path (`./x.moddef.yaml`, `../common/enums.moddef.yaml`).

### Resolution order
1. Local path import (relative to importing file).
2. Lockfile-pinned entry in the content-addressed cache.
3. Registry fetch (then cache + lockfile update).

### Cache
- Content-addressed: `~/.moddef/cache/<sha256>/` (override via `MODDEF_CACHE`).
- Index by `scope/name/version` → `sha256`.

### Registry protocol (static HTTPS, Go-module-proxy style)
- `GET /<scope>/<name>/@v/list` → newline-separated versions.
- `GET /<scope>/<name>/@v/<version>.info` → JSON metadata.
- `GET /<scope>/<name>/@v/<version>.zip` → package archive (contains the §19.4
  manifest + `.moddef`/`.moddef.yaml` files).
- No server-side database needed; a static file host suffices for v0.x.

### `moddef.lock`
- YAML, deterministic and sorted; one entry per **transitive** import.
- Each entry pins `uri`, resolved `version`, and `integrity` =
  `sha256:<hex>` of the **canonical `.moddef` binary** (ADR-0006).
- `moddef build`/`pack` verify integrity; mismatch → `MDE202`.

## Consequences

- Reproducible builds via the lockfile plus canonical-binary hashing.
- The official registry can be hosted as static files, and vendors can self-host.
- Lines up with `Import.checksum_sha256`, which is already in the proto.
