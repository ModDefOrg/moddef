# Contributing to ModDef

Thanks for your interest in ModDef. This page covers how contributions are
licensed and signed off.

## No CLA

There is no Contributor License Agreement. You keep the copyright to your
contribution, and you license it to the project under the license that already
applies to the files you change (see below).

## Developer Certificate of Origin

Every commit must carry a `Signed-off-by` trailer certifying that you wrote the
change or have the right to submit it under the project's license. This is the
[Developer Certificate of Origin](https://developercertificate.org/) 1.1. Add
the trailer by committing with `-s`:

```bash
git commit -s -m "Your message"
```

The trailer looks like this:

```
Signed-off-by: Jane Smith <jane@example.com>
```

Use your real name and an email you can be reached at. A DCO check runs on each
pull request.

## Licensing of contributions

ModDef uses different licenses for different components. Your contribution is
licensed under whichever license applies to the file you are changing:

- Code (`go/`, `proto/`, `schema/`, `fixtures/`, `tools/`, build files): Apache-2.0.
- The specification (`spec/`): CC-BY-4.0.
- Standard library data (`stdlib/`): CC0-1.0.

See [`LICENSE`](LICENSE) for the full breakdown. Apache-2.0 source files carry
an SPDX header; please keep it on new files.

## Before you open a pull request

- Run `make check` (lint, format check, schema and fixture drift).
- Keep the spec, proto, and fixtures in sync when you change the format;
  `make generate` and `make fixtures` regenerate the derived artifacts.
- After a proto change, commit the regenerated Go stubs in `go/genpb`: they are
  checked in so the Go module is go-gettable, and CI fails if they are stale
  (`make genpb-check` runs the same check locally).
