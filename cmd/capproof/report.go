package main

import (
	_ "embed"
	"html/template"
	"io"
	"os"
)

// The page is one file without outside resources, so it can be mailed or kept as a
// build artifact.
var (
	//go:embed report.html
	reportPage string
	//go:embed report.css
	reportCSS string
	//go:embed report.js
	reportJS string
)

// renderPage escapes all text through html/template, which matters here: the page shows
// text that an untrusted gateway wrote. Only our own style and script pass as they are.
func renderPage(w io.Writer, page, css, js string, v *view) error {
	t, err := template.New("report").Parse(page)
	if err != nil {
		return err
	}
	return t.Execute(w, struct {
		*view
		Data *view
		CSS  template.CSS
		JS   template.JS
	}{v, v, template.CSS(css), template.JS(js)})
}

func writeHTML(path string, rep *checkReport) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := renderPage(file, reportPage, reportCSS, reportJS, newView(rep)); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
