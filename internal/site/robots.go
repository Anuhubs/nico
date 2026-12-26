package site

import (
	"net/url"
	"regexp"
	"strings"
)

// Bot is a crawler run by, or feeding, an AI product.
type Bot struct {
	Token   string `json:"token"`
	Owner   string `json:"owner"`
	Purpose string `json:"purpose"` // search, user, training
	Note    string `json:"note"`
	UA      bool   `json:"ua"` // appears as a user agent in server logs
}

// Bots separates crawlers that decide whether you can be cited (search, user)
// from those that only collect training data. Blocking training is a business
// choice and is never scored as a fault.
var Bots = []Bot{
	{"OAI-SearchBot", "OpenAI", "search", "Builds the index behind ChatGPT search", true},
	{"ChatGPT-User", "OpenAI", "user", "Opens a page when a ChatGPT user asks; may not follow robots.txt", true},
	{"GPTBot", "OpenAI", "training", "Collects training data", true},
	{"PerplexityBot", "Perplexity", "search", "Builds the Perplexity index", true},
	{"Perplexity-User", "Perplexity", "user", "Opens a page when a user asks; may not follow robots.txt", true},
	{"Claude-SearchBot", "Anthropic", "search", "Improves Claude search results", true},
	{"Claude-User", "Anthropic", "user", "Opens a page when a Claude user asks", true},
	{"ClaudeBot", "Anthropic", "training", "Collects training data", true},
	{"Googlebot", "Google", "search", "Google Search, which AI Overviews and AI Mode draw on", true},
	{"Google-Extended", "Google", "training", "Robots.txt switch for Gemini training and grounding; never appears in logs", false},
	{"Bingbot", "Microsoft", "search", "Bing index, which Copilot draws on", true},
	{"Applebot", "Apple", "search", "Siri and Spotlight", true},
	{"Applebot-Extended", "Apple", "training", "Robots.txt switch for Apple AI training; never appears in logs", false},
	{"Amazonbot", "Amazon", "search", "Alexa answers and Amazon AI", true},
	{"DuckAssistBot", "DuckDuckGo", "user", "DuckDuckGo AI answers", true},
	{"MistralAI-User", "Mistral", "user", "Opens a page when a Le Chat user asks", true},
	{"meta-externalagent", "Meta", "training", "Training and product improvement at Meta", true},
	{"meta-externalfetcher", "Meta", "user", "Opens a page when a Meta AI user asks; may not follow robots.txt", true},
	{"CCBot", "Common Crawl", "training", "Open dataset used to train many models", true},
	{"Bytespider", "ByteDance", "training", "Collects training data", true},
}

type rule struct {
	allow bool
	path  string
}

type Robots struct {
	groups   map[string][]rule
	Sitemaps []string
}

// ParseRobots follows RFC 9309.
func ParseRobots(body string) Robots {
	r := Robots{groups: map[string][]rule{}}
	var agents []string
	inRules := false
	body = strings.TrimPrefix(body, "\ufeff")
	for _, line := range strings.FieldsFunc(body, func(c rune) bool { return c == '\n' || c == '\r' }) {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			if inRules {
				agents, inRules = nil, false
			}
			a := strings.ToLower(v)
			agents = append(agents, a)
			if _, ok := r.groups[a]; !ok {
				r.groups[a] = []rule{}
			}
		case "allow", "disallow":
			inRules = true
			if v == "" {
				continue
			}
			for _, a := range agents {
				r.groups[a] = append(r.groups[a], rule{k == "allow", v})
			}
		case "sitemap":
			r.Sitemaps = append(r.Sitemaps, v)
		}
	}
	return r
}

// Allowed reports whether the crawler with this product token may fetch path.
func (r Robots) Allowed(token, path string) bool {
	rules, ok := r.groups[strings.ToLower(token)]
	if !ok {
		rules = r.groups["*"]
	}
	if path == "" {
		path = "/"
	}
	path = unescape(path)
	best, allow := -1, true
	for _, x := range rules {
		if matchPath(unescape(x.path), path) {
			if n := len(x.path); n > best || (n == best && x.allow) {
				best, allow = n, x.allow
			}
		}
	}
	return allow
}

// Named reports whether robots.txt has a group for exactly this crawler.
func (r Robots) Named(token string) bool { _, ok := r.groups[strings.ToLower(token)]; return ok }

func unescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

func matchPath(pat, path string) bool {
	if !strings.ContainsAny(pat, "*$") {
		return strings.HasPrefix(path, pat)
	}
	end := strings.HasSuffix(pat, "$")
	pat = strings.TrimSuffix(pat, "$")
	parts := strings.Split(pat, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	e := "^" + strings.Join(parts, ".*")
	if end {
		e += "$"
	}
	re, err := regexp.Compile("(?s)" + e)
	return err == nil && re.MatchString(path)
}
