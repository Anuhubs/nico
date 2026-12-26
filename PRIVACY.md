# Privacy

GeoKeep has no servers, accounts, analytics, crash reports or update checks. The people who write it receive nothing.

## What is stored, and where

Everything is in one folder, shown on the *AI engines* page. By default:

- Windows: `%AppData%\GeoKeep`
- Mac: `~/Library/Application Support/GeoKeep`
- Linux: `~/.config/GeoKeep`

| File | Holds |
|---|---|
| `projects/` | Your brands, questions, answers and audits, as readable JSON |
| `engines.json` | Your API keys, **not encrypted**. On Mac and Linux only your user account can read it; on Windows it has your user folder's permissions |
| `network.jsonl` | The network log: time, purpose, host and path. Never contents or keys |

Delete the folder and every trace is gone. Backups never contain keys.

## What leaves your computer

| When | Who is contacted | What they receive |
|---|---|---|
| You audit a site or check a live page | That website | An ordinary page request that identifies itself as GeoKeep |
| You ask questions | The AI services you ticked | The question as written, your API key and, if set, your country |
| You ask Claude | Anthropic | As above, plus the library version, operating system and processor type that Anthropic's own code library adds |
| You press *Test and load models* | That AI service | Your API key |

**AI providers have their own rules.** Questions you send are handled under your agreement with that provider, which may keep them for a time. GeoKeep asks OpenAI and Perplexity's agent service not to store responses for later retrieval, but it cannot control what any provider logs. For complete privacy, use Ollama or paste answers in.

Server logs and drafts are read on your computer and not saved. The log reader drops visitor IP addresses and query strings.

If your system has a proxy configured (`HTTPS_PROXY`), requests go through it.

## How to check

- Open *Network log* in the app.
- All outbound traffic goes through one file, `internal/netx/netx.go`. A test fails if any of GeoKeep's own code opens a connection another way.
- Or watch it with a firewall such as Little Snitch, OpenSnitch or Wireshark.
