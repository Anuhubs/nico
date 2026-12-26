# Nico

Free, open source software that shows how visible your brand is in AI answers, and what to fix. It covers the same ground as the AI visibility tools from Semrush and HubSpot, but runs on your own computer. No account, no tracking, no subscription.

![Prompt test with sample data](docs/prompt-test.png)

*The brands in this picture are invented sample data.*

## Install

1. Download the file for your computer and unzip it: [Windows](https://github.com/Anuhubs/nico/releases/latest/download/nico-windows.zip), [Mac with Apple chip](https://github.com/Anuhubs/nico/releases/latest/download/nico-mac-apple-silicon.zip), [Mac with Intel chip](https://github.com/Anuhubs/nico/releases/latest/download/nico-mac-intel.zip), [Linux](https://github.com/Anuhubs/nico/releases/latest/download/nico-linux.zip). ARM versions are on the [Releases page](https://github.com/Anuhubs/nico/releases/latest).
2. Open it:
   - **Windows:** double-click `nico.exe`. If SmartScreen appears, choose *More info*, then *Run anyway*.
   - **Mac:** double-click `nico`. The first time, macOS will block it: go to *System Settings > Privacy & Security* and choose *Open Anyway*.
   - **Linux:** run `./nico`.
3. Your browser opens the app. Closing the terminal window stops it.

The warnings appear because the files are not signed with a paid developer certificate. To check a download, compare it with `SHA256SUMS`, or build it yourself.

## What it does

| | |
|---|---|
| **Prompt test** | Runs the same prompts across ChatGPT, Gemini, Perplexity, Claude, Grok, DeepSeek, Mistral, local models and any OpenAI-compatible service, then scores your brand from 0 to 100 on each. Use your own prompts or suggestions for 20 industries. |
| **Share of voice** | Compares you with competitors, over time and per LLM, with a likely range so small samples do not mislead. |
| **Cited sites** | Lists the sites AI answers draw on, and which of them name competitors but leave you out. |
| **Website audit** | Reads up to 500 pages the way an AI crawler does and grades access, structure, evidence and identity. |
| **What to do next** | Turns all of that into one ranked list. |
| **Content checker** | Tests a draft against the question it should answer. |
| **Server log reader** | Shows which AI crawlers visit and which AI tools send you visitors. |
| **File builders** | Write robots.txt, structured data and llms.txt. |
| **Reports** | A printable report, CSV exports, and full backup and restore. |

## How the score works

Each answer earns up to 100 points, and the score is the average over all answers.

| Points | For |
|---|---|
| 50 | Naming your brand |
| up to 30 | Naming you before competitors: 30 for first, 20 for second, 10 for third, 5 after that |
| 20 | Citing your website |

If an answer lists no sources, or you track no competitors, that part is left out and the rest is scaled up to 100. Prompts that contain your brand name do not count. This is Nico's own formula, not an industry standard. LLMs answer differently each time, so run each prompt 3 or more times before you trust a small change.

## What it costs

Nico is free. The audit, content checker, log reader and builders need nothing else. For AI answers, choose one:

- **Paste them in.** Run the prompt in the app you already use and paste the reply. Free.
- **Ollama.** Runs a model on your computer. Free, but it has no web search, so it shows what a model remembers rather than what it finds.
- **Your own API key.** You pay the provider directly for each prompt.

## What it cannot do

- **No search volumes, backlinks or keyword database.** Those come from huge crawls and purchased data that a program on your computer cannot have.
- **API answers are not identical to the apps.** The apps add their own instructions, memory and location. Follow the trend, and paste in a few real answers now and then to compare.
- **No Google AI Overviews by API**, because Google offers none. Paste those in.
- **The audit score is a checklist, not a ranking prediction.** AI companies do not publish how they choose sources. Each check says whether it rests on documentation, research or common sense.
- **Tone is a rough count of English words.**

## Privacy

Data stays in one folder on your computer. Nico contacts only the websites you audit and the LLMs you connect, and lists every request in its **Network log**. Details, including what AI providers receive, are in [PRIVACY.md](PRIVACY.md).

## Share it inside a company

Run it on one internal machine and give colleagues the address and password:

```bash
NICO_PASSWORD='choose-a-long-one' ./nico -addr 0.0.0.0:8733 -no-open
```

Or with Docker:

```bash
docker build -t nico . && docker run -p 8733:8733 -v nico:/data -e NICO_PASSWORD='choose-a-long-one' nico
```

Everyone shares one password and sees every project. The connection is plain HTTP, so put it behind your company's HTTPS proxy or VPN, and never expose it to the internet. See [SECURITY.md](SECURITY.md).

## Command line

Audit a site and fail a build if the score drops below 70:

```bash
nico audit example.com -pages 50 -min 70
```

Run all of a project's prompts once, for use with cron:

```bash
nico run "My Brand" -samples 3
```

To carry Nico on a USB stick, create a folder named `nico-data` next to the program. It will keep its data there.

## Build it yourself

You need [Go](https://go.dev/dl/).

```bash
go build -o nico .
```

`scripts/build.sh` makes the downloads for every system. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Use it, change it and share it, at work or at home. Nico is not affiliated with any company named here.
