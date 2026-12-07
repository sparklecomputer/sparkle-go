# Contributing

Open an issue for a bug or a request. Pull requests are welcome.

You need Go 1.24 or later, [Task](https://taskfile.dev) and golangci-lint:

```sh
task test:race
task lint
```

`internal/spectest` is a module of its own, so that the SDK has no dependencies. It checks the SDK
against `openapi.yaml`, the public API's spec: it fails when an operation has no method, a request
isn't valid, or a response field or enum value is missing. When the API changes, `task spec` fetches the
current spec and runs these tests. Don't edit `openapi.yaml` by hand.

To release, add the version to `CHANGELOG.md`, push a tag such as `v0.1.0`, and run
`task release`, which writes the GitHub release.
