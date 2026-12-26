# Security

Please report a vulnerability through GitHub's *Security > Report a vulnerability*, not in a public issue.

## How it is protected

- By default the app answers only on `127.0.0.1` and rejects requests with any other host name, which stops DNS rebinding.
- Every change needs a header that other websites cannot send, which stops cross-site requests.
- The page loads nothing from outside, enforced by a content security policy. Text from websites and AI answers is never treated as HTML.
- API keys are never sent back to the browser. Changing a service's address erases its key.
- Audits refuse private and local addresses unless you start with `-allow-private`. When a proxy is configured, only the address as written is checked, because the proxy looks up the name.

## Limits when shared

- There is one password and no user accounts. Anyone with it can read, change and delete every project, and spend money on the connected AI services.
- A colleague can point the Ollama or "Other" connection at an internal address. Share it only with people you trust.
- Traffic is not encrypted. Use an HTTPS proxy or VPN.
