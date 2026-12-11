package service

import (
	"bytes"
	"sort"
	"text/template"

	"github.com/mioxin/kartg/internal/i18n"
	"github.com/mioxin/kartg/internal/models"
)

const actTemplateText = `<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>{{.Title}}</title>
<style>
body { font-family: Arial, sans-serif; max-width: 800px; margin: 40px auto; padding: 20px; }
h1 { text-align: center; margin-bottom: 30px; font-size: 1.5em; }
table { width: 100%; border-collapse: collapse; margin: 20px 0; }
th, td { border: 1px solid #333; padding: 8px 12px; text-align: left; }
th { background-color: #f5f5f5; }
.total { font-weight: bold; margin: 20px 0; }
.type-breakdown { margin: 10px 0 20px 20px; }
.type-breakdown li { margin: 4px 0; }
.signatures { display: flex; justify-content: space-between; margin-top: 60px; }
.signature { width: 45%; text-align: center; }
.signature-line { border-bottom: 1px solid #333; margin-top: 40px; padding-top: 8px; }
.date { margin-top: 40px; }
@media print { body { margin: 0; } }
</style>
</head>
<body>

<h1>{{.Title}}</h1>

<p>{{.Customer}} {{.IssuedBy}}</p>
<p>{{.To}} {{.Supplier}} {{.FollowingCartridges}}:</p>

<table>
<thead>
<tr>
<th>№</th>
<th>{{.CartridgeIDHeader}}</th>
<th>{{.ModelHeader}}</th>
</tr>
</thead>
<tbody>
{{range $i, $c := .Cartridges}}
<tr><td>{{inc $i}}</td><td>{{$c.ID}}</td><td>{{$c.Model}}</td></tr>
{{end}}
</tbody>
</table>

<p class="total">{{.TotalIssued}}</p>

<ul class="type-breakdown">
{{range .TypeBreakdown}}
<li>{{.CartridgesOfType}}</li>
{{end}}
</ul>

<div class="signatures">
<div class="signature">
<b>{{.SignatureCustomer}}</b>
<div class="signature-line">&nbsp;</div>
</div>
<div class="signature">
<b>{{.SignatureContractor}}</b>
<div class="signature-line">&nbsp;</div>
</div>
</div>

<p class="date"><b>{{.DateLabel}}:</b> {{.Date}}</p>

</body>
</html>`

type TypeBreakdown struct {
	ModelType       string
	Count           int
	CartridgesOfType string
}

type ActData struct {
	Cartridges         []models.Cartridge
	TotalCount         int
	TypeBreakdown      []TypeBreakdown
	Date               string
	Customer           string
	Supplier           string
	Lang               string
	Title              string
	IssuedBy           string
	To                 string
	FollowingCartridges string
	TotalIssued        string
	CartridgeIDHeader  string
	ModelHeader        string
	SignatureCustomer  string
	SignatureContractor string
	DateLabel          string
}

var actTemplate *template.Template

func init() {
	funcMap := template.FuncMap{
		"inc": func(i int) int {
			return i + 1
		},
	}

	actTemplate = template.Must(template.New("act").Funcs(funcMap).Parse(actTemplateText))
}

func generateActHTML(cartridges []models.Cartridge, date, customer, supplier string, lang i18n.Language) string {
	// Подсчёт по типам
	typeCount := make(map[string]int)
	for _, c := range cartridges {
		if c.Model != "" {
			typeCount[c.Model]++
		} else {
			typeCount[i18n.TR(lang, "act.model_not_specified", nil)]++
		}
	}

	// Сортируем типы для гарантированного порядка
	var sortedModelTypes []string
	for modelType := range typeCount {
		sortedModelTypes = append(sortedModelTypes, modelType)
	}
	sort.Strings(sortedModelTypes)

	var typeBreakdown []TypeBreakdown
	for _, modelType := range sortedModelTypes {
		typeBreakdown = append(typeBreakdown, TypeBreakdown{
			ModelType:       modelType,
			Count:           typeCount[modelType],
			CartridgesOfType: i18n.TR(lang, "act.cartridges_of_type", map[string]interface{}{
				"ModelType": modelType,
				"Count":     typeCount[modelType],
			}),
		})
	}

	data := ActData{
		Cartridges:            cartridges,
		TotalCount:            len(cartridges),
		TypeBreakdown:         typeBreakdown,
		Date:                  date,
		Customer:              customer,
		Supplier:              supplier,
		Lang:                  string(lang),
		Title:                 i18n.TR(lang, "act.title", nil),
		IssuedBy:              i18n.TR(lang, "act.issued_by", nil),
		To:                    i18n.TR(lang, "act.to", nil),
		FollowingCartridges:   i18n.TR(lang, "act.following_cartridges", nil),
		TotalIssued:           i18n.TR(lang, "act.total_issued", map[string]interface{}{"TotalCount": len(cartridges)}),
		CartridgeIDHeader:     i18n.TR(lang, "export.header.cartridge_id", nil),
		ModelHeader:           i18n.TR(lang, "export.header.model", nil),
		SignatureCustomer:     i18n.TR(lang, "act.signature_customer", nil),
		SignatureContractor:   i18n.TR(lang, "act.signature_contractor", nil),
		DateLabel:             i18n.TR(lang, "act.date", nil),
	}

	var buf bytes.Buffer
	if err := actTemplate.Execute(&buf, data); err != nil {
		return i18n.TR(lang, "act.error_generating", nil)
	}

	return buf.String()
}
