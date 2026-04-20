package derper

import (
	"bytes"
	_ "embed"
	"html/template"
)

type dashboardViewData struct {
	AdminEnabled      bool
	TailscaleEnabled  bool
	FetchInterval     string
	RecheckInterval   string
	UpdateInterval    string
	TestConcurrency   int
	BaselineBandwidth float64
}

//go:embed templates/dashboard.html
var dashboardHTML string

var dashboardTemplate = template.Must(template.New("dashboard").Parse(dashboardHTML))

func (d *Derper) renderDashboard() (string, error) {
	data := dashboardViewData{
		AdminEnabled:      d.config.AdminToken != "",
		TailscaleEnabled:  d.config.Account != "" && d.config.ApiKey != "",
		FetchInterval:     d.config.FetchInterval.String(),
		RecheckInterval:   d.config.DERPMapPolicy.RecheckInterval.String(),
		UpdateInterval:    d.config.UpdateInterval.String(),
		TestConcurrency:   d.config.DERPMapPolicy.TestConcurrency,
		BaselineBandwidth: d.config.DERPMapPolicy.BaselineBandwidth,
	}

	var buf bytes.Buffer
	if err := dashboardTemplate.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}
