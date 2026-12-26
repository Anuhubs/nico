# GeoKeep

Free, open source software that shows how visible your brand is in AI answers, and what to fix. It covers the same ground as the AI visibility tools from Semrush and HubSpot, but runs on your own computer. No account, no tracking, no subscription.

![Overview page with sample data](docs/overview.png)

*The brands in this picture are invented sample data.*

## Install

1. Download the file for your computer from the **Releases** page and unzip it.
2. Open it:
   - **Windows:** double-click `geokeep.exe`. If SmartScreen appears, choose *More info*, then *Run anyway*.
   - **Mac:** double-click `geokeep`. The first time, macOS will block it: go to *System Settings > Privacy & Security* and choose *Open Anyway*.
   - **Linux:** run `./geokeep`.
3. Your browser opens the app. Closing the terminal window stops it.

The warnings appear because the files are not signed with a paid developer certificate. To check a download, compare it with `SHA256SUMS`, or build it yourself.

## What it does

| | |
|---|---|
| **AI visibility** | Asks ChatGPT, Gemini, Perplexity, Claude, Ollama or any OpenAI-compatible service your customers' questions. Records who is named, in what order and in what tone. |
| **Share of voice** | Compares you with competitors, over time and per engine, with a likely range so small samples do not mislead. |
| **Cited sites** | Lists the sites AI answers draw on, and which of them name competitors but leave you out. |
| **Website audit** | Reads up to 500 pages the way an AI crawler does and grades access, structure, evidence and identity. |
| **What to do next** | Turns all of that into one ranked list. |
| **Content checker** | Tests a draft against the question it should answer. |
| **Server log reader** | Shows which AI crawlers visit and which AI tools send you visitors. |
| **File builders** | Write robots.txt, structured data and llms.txt. |
| **Reports** | A printable report, CSV exports, and full backup and restore. |

## What it costs

GeoKeep is free. The audit, content checker, log reader and builders need nothing else. For AI answers, choose one:

- **Paste them in.** Ask the question in the app you already use and paste the reply. Free.
- **Ollama.** Runs a model on your computer. Free, but it has no web search, so it shows what a model remembers rather than what it finds.
- **Your own API key.** You pay the provider directly for each question.

## What it cannot do

- **No search volumes, backlinks or keyword database.** Those come from huge crawls and purchased data that a program on your computer cannot have.
- **API answers are not identical to the apps.** The apps add their own instructions, memory and location. Follow the trend, and paste in a few real answers now and then to compare.
- **No Google AI Overviews by API**, because Google offers none. Paste those in.
- **The audit score is a checklist, not a ranking prediction.** AI companies do not publish how they choose sources. Each check says whether it rests on documentation, research or common sense.
- **Tone is a rough count of English words.**

## Privacy

Data stays in one folder on your computer. GeoKeep contacts only the websites you audit and the AI services you connect, and lists every request in its **Network log**. Details, including what AI providers receive, are in [PRIVACY.md](PRIVACY.md).

## Share it inside a company

Run it on one internal machine and give colleagues the address and password:

```bash
GEOKEEP_PASSWORD='choose-a-long-one' ./geokeep -addr 0.0.0.0:8733 -no-open
```

Or with Docker:

```bash
docker build -t geokeep . && docker run -p 8733:8733 -v geokeep:/data -e GEOKEEP_PASSWORD='choose-a-long-one' geokeep
```

Everyone shares one password and sees every project. The connection is plain HTTP, so put it behind your company's HTTPS proxy or VPN, and never expose it to the internet. See [SECURITY.md](SECURITY.md).

## Command line

Audit a site and fail a build if the score drops below 70:

```bash
geokeep audit example.com -pages 50 -min 70
```

Ask all of a project's questions once, for use with cron:

```bash
geokeep run "My Brand" -samples 3
```

To carry GeoKeep on a USB stick, create a folder named `geokeep-data` next to the program. It will keep its data there.

## Build it yourself

You need [Go](https://go.dev/dl/).

```bash
go build -o geokeep .
```

`scripts/build.sh` makes the downloads for every system. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Use it, change it and share it, at work or at home. GeoKeep is not affiliated with any company named here.
