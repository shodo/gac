# gac — Go Access Control

gac is an authorization library for Go: it decides whether a subject may perform an action on a resource.

## Status

Experimental. Not ready for production use.

gac is built by a semi-autonomous software factory: every change is designed with
[OpenSpec](https://github.com/Fission-AI/OpenSpec), then implemented and reviewed by AI agents
in pull requests, with a human approving the final merge. Pull requests opened by bots are expected.

## Requirements

- Go 1.27 or later

## Installation

```sh
go get github.com/shodo/gac
```

## Development

Run all checks (formatting, vet, tests) before opening a pull request:

```sh
make check
```

## Contributing

Every change starts as an OpenSpec change in `openspec/changes/<name>/`
(proposal, design, specs, tasks). Once the change is merged into `main`, the factory implements it
and opens a pull request.

## License

Licensed under the [Apache License 2.0](LICENSE).
