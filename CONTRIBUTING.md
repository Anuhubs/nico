# Contributing

Ideas, bug reports and changes are welcome.

Before you send a change, run:

```bash
gofmt -l . && go vet ./... && go test ./...
```

## Rules that keep the promise

1. No telemetry, accounts or update checks, not even optional ones.
2. All outbound traffic goes through `internal/netx`, so it shows in the network log.
3. The page loads nothing from other sites.
4. New audit checks must state their basis honestly: `documented`, `research` or `heuristic`.

## Where things are

| Folder | Holds |
|---|---|
| `internal/site` | Crawler, robots.txt rules, audit checks. Add AI crawlers to the list in `robots.go` |
| `internal/engines` | Connections to AI services |
| `internal/insight` | Visibility figures and the action list |
| `internal/logs` | Server log reader |
| `internal/store` | Files on disk |
| `internal/server` | Local web server; the page itself is in `web/`, plain JavaScript with no build step |

## Make a release

Push a tag such as `v1.0.0`, or publish a release with a new tag on GitHub. GitHub Actions runs the tests, builds every download and publishes them.
