package server

import (
	"html/template"
	"io"
	"time"

	"nico/internal/insight"
	"nico/internal/site"
	"nico/internal/store"
)

var reportT = template.Must(template.New("r").Funcs(template.FuncMap{
	"max": func(n int, xs any) any {
		switch v := xs.(type) {
		case []insight.Source:
			if len(v) > n {
				return v[:n]
			}
		case []insight.Action:
			if len(v) > n {
				return v[:n]
			}
		}
		return xs
	},
	"label": func(id string) string {
		for _, e := range store.DefaultEngines() {
			if e.ID == id {
				return e.Label
			}
		}
		return id
	},
	"date": func(t time.Time) string { return t.Format("2 January 2006") },
}).Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>AI visibility report: {{.P.Brand.Name}}</title><style>
body{font:15px/1.5 system-ui,sans-serif;color:#191919;max-width:820px;margin:40px auto;padding:0 20px}h1{font-size:28px;margin:0}h2{font-size:18px;margin:36px 0 8px}
p{max-width:65ch}.sub{color:#666}.wrap{overflow-x:auto}table{border-collapse:collapse;width:100%}th,td{text-align:left;padding:6px 10px 6px 0;border-bottom:1px solid #ddd;vertical-align:top}th{font-weight:600;color:#555;font-size:13px}
td.n,th.n{text-align:right;font-variant-numeric:tabular-nums}.figs{display:flex;flex-wrap:wrap;gap:12px 36px;margin:20px 0}.figs b{display:block;font-size:28px;font-weight:600}.figs span{color:#555;font-size:13px}
tr{break-inside:avoid}.demo{border:1px solid #999;padding:8px 12px}@media print{body{margin:0 auto}}</style>
<h1>AI visibility report: {{.P.Brand.Name}}</h1><p class="sub">{{date .Now}}. Made with Nico on the author's own computer.</p>
{{if .P.Demo}}<p class="demo"><b>Sample data.</b> The brands, answers and sites in this report are invented.</p>{{end}}
<div class="figs"><div><b>{{printf "%.0f" .I.Score}}/100</b><span>Nico score</span></div><div><b>{{printf "%.0f" .I.Visible.Pct}}%</b><span>of answers name {{.P.Brand.Name}}<br>likely range {{printf "%.0f" .I.Visible.Low}} to {{printf "%.0f" .I.Visible.High}}%</span></div>
<div><b>{{printf "%.0f" .I.Share}}%</b><span>share of tracked brand mentions</span></div>
<div><b>{{printf "%.0f" .I.Cited.Pct}}%</b><span>of answers with sources cite your site</span></div>
{{if .A}}<div><b>{{.A.Score}}/100</b><span>website readiness</span></div>{{end}}</div>
<p>Based on {{.I.Answers}} answers to prompts that do not name the brand. Answers fetched through an API can differ from what people see in the apps, so watch the trend more than any single figure.</p>
<h2>You and your competitors</h2><div class="wrap"><table><tr><th>Brand<th class="n">Score<th class="n">Named in<th class="n">Likely range<th class="n">Share of mentions<th class="n">Average position</tr>
{{range .I.Brands}}<tr><td>{{if .You}}<b>{{.Name}}</b>{{else}}{{.Name}}{{end}}<td class="n">{{printf "%.0f" .Score}}<td class="n">{{printf "%.0f" .Visible.Pct}}%<td class="n">{{printf "%.0f" .Visible.Low}} to {{printf "%.0f" .Visible.High}}%<td class="n">{{printf "%.0f" .Share}}%<td class="n">{{if .AvgRank}}{{printf "%.1f" .AvgRank}}{{else}}-{{end}}</tr>{{end}}</table></div>
<h2>Score by LLM</h2><div class="wrap"><table><tr><th>LLM<th class="n">Score<th class="n">Names you</tr>{{range .I.Engines}}<tr><td>{{label .Engine}}<td class="n">{{printf "%.0f" .Score}}<td class="n">{{.Visible.Hits}} of {{.Visible.N}}</tr>{{end}}</table></div>
<h2>What to do next</h2><div class="wrap"><table><tr><th>Priority<th>Action<th>How</tr>{{range max 12 .Plan}}<tr><td>{{.Priority}}<td><b>{{.Title}}</b><br>{{.Why}}<td>{{.Fix}}</tr>{{else}}<tr><td colspan="3">Nothing yet. Run an audit or collect answers first.</tr>{{end}}</table></div>
<h2>Prompts</h2><div class="wrap"><table><tr><th>Prompt<th class="n">Score<th class="n">You are named<th>Competitors named more often</tr>{{range .I.Prompts}}{{if .Visible.N}}<tr><td>{{.Text}}<td class="n">{{printf "%.0f" .Score}}<td class="n">{{.Visible.Hits}} of {{.Visible.N}}<td>{{range $i,$r := .Rivals}}{{if $i}}, {{end}}{{$r}}{{else}}-{{end}}</tr>{{end}}{{end}}</table></div>
<h2>Sites AI tools cite</h2><div class="wrap"><table><tr><th>Site<th>Belongs to<th class="n">Answers citing it<th class="n">Of these, leave you out</tr>{{range max 20 .I.Sources}}<tr><td>{{.Host}}<td>{{if eq .Owner "you"}}You{{else if .Owner}}{{.Owner}}{{else}}Other{{end}}<td class="n">{{.Answers}}<td class="n">{{.Gap}}</tr>{{end}}</table></div></html>`))

func report(w io.Writer, p store.Project, in insight.Insight, au *site.Audit) error {
	return reportT.Execute(w, map[string]any{"P": p, "I": in, "A": au, "Plan": insight.Plan(in, au), "Now": time.Now()})
}
