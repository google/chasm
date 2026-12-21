# Contributing to Chasm

Thank you for your interest in contributing to the Chasm project!

We welcome contributions from the community, including bug fixes, feature
enhancements, documentation improvements, and new language SDK ports.

---

## 1. Contributor License Agreement (CLA)

Contributions to this project must be accompanied by a Contributor License
Agreement (CLA). You (or your employer) retain the copyright to your
contribution; this simply gives us permission to use and redistribute your
contributions as part of the project. Head over to
<https://cla.developers.google.com/> to see your current agreements on file or
to sign a new one.

You generally only need to submit a CLA once, so if you've already submitted one
(even if it was for a different project), you probably don't need to do it
again.

---

## 2. Development workflow

### Prerequisites

* **Go**: Version 1.23 or higher.
* **Python** (for the Python engine): Version 3.10 or higher.
* **Node.js** (for the TypeScript engine): Version 20 or higher.
* **Protocol Buffers** (optional, for modifying `.proto` schemas): either
  [`buf`](https://buf.build) (`buf generate`, from the repository root), or
  `protoc` with `protoc-gen-go` (`go generate ./proto/...`, from `go/`).

### Local build and test

1. Clone the repository:
   ```bash
   git clone https://github.com/google/chasm.git
   cd chasm
   ```

2. Run the unit tests and the conformance suite (the Go engine is a module in
   the `go/` directory):
   ```bash
   cd go
   go test -race ./...
   ```
   The conformance suite (`go/conformance`) runs every case in
   `spec/conformance/cases` against the Go engine.

3. Build the CLI tool (from `go/`):
   ```bash
   go build -o ../bin/chasm ./cmd/chasm
   cd ..
   ```

4. Run sample machines:
   ```bash
   bin/chasm run --spawn bash samples/unix_diag.yaml
   ```

### Python engine

The Python engine is in the `python/` directory. Its protobuf code is
generated from `spec/proto` when the package is built, and is not checked in.

```bash
cd python
python -m venv .venv && . .venv/bin/activate
pip install -e ".[dev]"   # Also: ".[dev,re2]" for the RE2 backend.
python -m pytest          # Unit tests and the conformance suite.
ruff check . && ruff format --check .
```

Run `pip install -e .` again after changing the schema.

### TypeScript engine

The TypeScript engine is in the `typescript/` directory. It has no runtime
dependencies and uses Node's built-in test runner.

```bash
cd typescript
npm install
npm run typecheck
npm run build
npm run build:web
npm test                  # Unit tests and the conformance suite.
```

---

## 3. Coding standards

* **Go Code:** Format code using `gofmt` and check for issues using `golangci-lint` or `go vet`.
* **Python Code:** Format and lint code with `ruff` (configured in
  `python/pyproject.toml`), and use type annotations. Drive the engine with
  virtual time in tests rather than real-time sleeps.
* **TypeScript Code:** Keep strict TypeScript compilation clean (`npm run
  typecheck`) across `src/`, `tests/`, and `examples/web/`. Drive timing tests
  with `FakeClock` rather than real-time sleeps.
* **Comments:** Maintain concise inline comments and preserve documentation context.
* **Testing:** Ensure all new features or bug fixes include corresponding unit
  tests. Use the virtual clock (`chasmtest.FakeClock`) for timing behaviour,
  rather than real-time sleeps.

---

## 4. Changing the specification or schema

The specification (`spec/chasm_specification.md`), the schema
(`spec/proto`) and the conformance suite (`spec/conformance`) define Chasm for
every engine. A change to behaviour or schema must include all of the
following in the same pull request:

1. The specification change, and an entry in `spec/CHANGELOG.md`.
2. The schema change, if any. It must pass `buf lint` and `buf breaking`.
   Regenerate the Go code with `buf generate` (from the repository root), or
   `go generate ./proto/...` (from `go/`).
3. New or updated conformance cases covering the change.
4. For each engine, either an implementation that passes the cases, or an
   entry in that engine's `known_failures.txtpb` explaining the gap.

### Adding a conformance case

Add a textproto file under `spec/conformance/cases/<category>/`. The case's
`name` must match its path without the extension, for example
`timeout/global_timeout`. Cite the specification sections it exercises with
`spec_ref` (the heading anchors), and assert only observable behaviour.

---

## 5. Releases

The specification and each engine are versioned separately, with Git tags:

* `spec/vX.Y.Z` for the specification, schema and conformance suite.
* `go/vX.Y.Z` for the Go engine. Go users depend on the module
  `github.com/google/chasm/go`, for example
  `go get github.com/google/chasm/go@vX.Y.Z`.
* `python/vX.Y.Z` for the Python engine (package
  [`chasm-engine`](https://pypi.org/project/chasm-engine/) on PyPI, version set
  in `python/pyproject.toml`; placeholder registered, first full release
  planned for `v0.1.0`).
* `typescript/vX.Y.Z` for the TypeScript engine (package
  [`chasm-engine`](https://www.npmjs.com/package/chasm-engine) on npm, version
  set in `typescript/package.json`; placeholder registered, first full release
  planned for `v0.1.0`).

---

## 6. Documentation guidelines

When authoring or revising documentation:

* Follow the [Google Developer Documentation Style Guide](https://developers.google.com/style).
* Use sentence case for headings (e.g., `## Core engine architecture`).
* Use active voice and clear, accessible language.
* Wrap text at 80 characters where applicable.

---

## 7. Submitting pull requests

1. Fork the repository and create a feature branch.
2. Commit changes with clear, descriptive commit messages.
3. Verify that all tests pass locally.
4. Submit a Pull Request (PR) against the `main` branch.
