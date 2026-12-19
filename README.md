# gac — Go Access Control

gac is an authorization service written in Go: it decides whether a subject may perform an action
on a resource. Other applications call its API; it stores its data in PostgreSQL.

## Status

Experimental. Not ready for production use.

gac is built by a semi-autonomous software factory: every change is designed with
[OpenSpec](https://github.com/Fission-AI/OpenSpec), then implemented and reviewed by AI agents
in pull requests, with a human approving the final merge. Pull requests updated by bots are expected.

## Requirements

- Go 1.27 or later
- Docker, for PostgreSQL and the service tests

## Development

Run the formatting check, `go vet` and the unit tests:

```sh
make check
```

How to run the service locally and its service tests will be documented as they are added.

Conventions for code, architecture and tests are in [AGENTS.md](AGENTS.md).

## Contributing

Every change starts as an OpenSpec change in `openspec/changes/<name>/`
(proposal, design, specs, tasks), on its own branch and pull request. Once the design is ready,
the factory implements it on the same branch.

## License

Licensed under the [Apache License 2.0](LICENSE).
