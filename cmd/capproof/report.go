package main

import (
	_ "embed"
	"html/template"
	"os"

	"github.com/NAMAN-VERMA-02/capproof/internal/runner"
)

//go:embed report.html
var reportPage string

// html/template escapes everything, which matters here: the page shows text that an
// untrusted gateway wrote.
var reportTemplate = template.Must(template.New("report").Funcs(template.FuncMap{
	"held": func(verdict string) bool { return verdict == runner.Held },
	// bar is the bill as a share of the drawn width, where the cap sits at 40%.
	"bar": func(pct float64) float64 { return min(pct*0.4, 100) },
}).Parse(reportPage))

func writeHTML(path string, rep *checkReport) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := reportTemplate.Execute(file, rep); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
