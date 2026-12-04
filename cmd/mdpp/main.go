package main

import (
	"bytes"
	"encoding/json"
	"flag"
	stdfmt "fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"m31labs.dev/mdpp"
	mdppfmt "m31labs.dev/mdpp/fmt"
	mdpplint "m31labs.dev/mdpp/lint"
	"m31labs.dev/sirena"
	"m31labs.dev/sirena/fence"
)

const (
	exitOK       = 0
	exitFindings = 1
	exitError    = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return exitError
	}

	switch args[0] {
	case "render":
		return runRender(args[1:], stdin, stdout, stderr)
	case "parse":
		return runParse(args[1:], stdin, stdout, stderr)
	case "fmt", "format":
		return runFormat(args[1:], stdin, stdout, stderr)
	case "lint":
		return runLint(args[1:], stdin, stdout, stderr)
	case "version", "--version", "-v":
		stdfmt.Fprintf(stdout, "mdpp %s (spec %s)\n", mdpp.Version, mdpp.SpecVersion)
		return exitOK
	case "help", "-h", "--help":
		printUsage(stdout)
		return exitOK
	default:
		stdfmt.Fprintf(stderr, "mdpp: unknown command %q\n\n", args[0])
		printUsage(stderr)
		return exitError
	}
}

func runRender(args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	fs := newFlagSet("render", stderr)
	output := fs.String("o", "", "write output to file")
	fs.StringVar(output, "out", "", "write output to file")
	fs.StringVar(output, "output", "", "write output to file")
	format := fs.String("format", "html", `output format: "html" or "slides"`)
	unsafeHTML := fs.Bool("unsafe-html", false, "allow raw HTML passthrough")
	headingIDs := fs.Bool("heading-ids", true, "render heading id attributes")
	noHeadingIDs := fs.Bool("no-heading-ids", false, `skip auto id="..." on headings`)
	uniqueHeadingIDs := fs.Bool("unique-heading-ids", false, "use unique heading IDs and matching TOC links")
	highlight := fs.Bool("highlight", false, "render highlighted code")
	hardWraps := fs.Bool("hard-wraps", false, "render soft line breaks as <br>")
	wrapEmoji := fs.Bool("emoji", false, "wrap emoji in accessible spans")
	mathMode := fs.String("math", "server", "math rendering mode: server, raw, omit")
	profile := fs.String("profile", "markdown++", `dialect to read: "markdown++" or "gfm"`)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return exitOK
		}
		return exitError
	}
	if fs.NArg() > 1 {
		stdfmt.Fprintln(stderr, "mdpp render: expected at most one input file")
		return exitError
	}
	outputFormat := strings.ToLower(*format)
	switch outputFormat {
	case "", "html", "slides":
	case "pdf":
		stdfmt.Fprintln(stderr, "mdpp render: PDF rendering moved to m31labs.dev/mdpp/pdf")
		return exitError
	default:
		stdfmt.Fprintf(stderr, "mdpp render: unknown output format %q\n", *format)
		return exitError
	}
	if *noHeadingIDs {
		*headingIDs = false
	}

	src, _, err := readInput(optionalArg(fs.Args()), stdin)
	if err != nil {
		stdfmt.Fprintf(stderr, "mdpp render: %v\n", err)
		return exitError
	}
	parseProfile, ok := mdpp.ParseProfileByName(*profile)
	if !ok {
		stdfmt.Fprintf(stderr, "mdpp render: unknown profile %q (want markdown++ or gfm)\n", *profile)
		return exitError
	}
	doc, err := mdpp.ParseWithOptions(src, mdpp.ParseOptions{Profile: parseProfile})
	if err != nil {
		stdfmt.Fprintf(stderr, "mdpp render: parse: %v\n", err)
		return exitError
	}
	renderOpts, err := renderOptions(*headingIDs, *highlight, *unsafeHTML, *hardWraps, *wrapEmoji, *mathMode)
	if err != nil {
		stdfmt.Fprintf(stderr, "mdpp render: %v\n", err)
		return exitError
	}

	renderOpts.UniqueHeadingIDs = *uniqueHeadingIDs && !*noHeadingIDs
	if outputFormat == "slides" {
		mdpp.SplitSlides(doc)
	}
	out, err := mdpp.Render(doc, renderOpts)
	if err != nil {
		stdfmt.Fprintf(stderr, "mdpp render: %v\n", err)
		return exitError
	}
	if err := writeOutput(*output, stdout, out); err != nil {
		stdfmt.Fprintf(stderr, "mdpp render: %v\n", err)
		return exitError
	}
	return exitOK
}

func runParse(args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	fs := newFlagSet("parse", stderr)
	jsonOut := fs.Bool("json", false, "write the parsed AST as JSON")
	compact := fs.Bool("compact", false, "write compact JSON")
	pretty := fs.Bool("pretty", true, "pretty-print JSON")
	diagnosticsOnly := fs.Bool("diagnostics-only", false, "emit only diagnostics, suppressing the AST")
	includeOutline := fs.Bool("outline", false, "include the outline with original-byte section spans")
	profile := fs.String("profile", "markdown++", `dialect to read: "markdown++" or "gfm"`)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return exitOK
		}
		return exitError
	}
	if fs.NArg() > 1 {
		stdfmt.Fprintln(stderr, "mdpp parse: expected at most one input file")
		return exitError
	}
	if !*jsonOut {
		// JSON is currently the only stable parse output. Keep the flag accepted
		// so scripts can spell the contract explicitly.
		*jsonOut = true
	}

	src, name, err := readInput(optionalArg(fs.Args()), stdin)
	if err != nil {
		stdfmt.Fprintf(stderr, "mdpp parse: %v\n", err)
		return exitError
	}
	parseProfile, ok := mdpp.ParseProfileByName(*profile)
	if !ok {
		stdfmt.Fprintf(stderr, "mdpp parse: unknown profile %q (want markdown++ or gfm)\n", *profile)
		return exitError
	}
	doc, err := mdpp.ParseWithOptions(src, mdpp.ParseOptions{Profile: parseProfile})
	if err != nil {
		stdfmt.Fprintf(stderr, "mdpp parse: %v\n", err)
		return exitError
	}
	diagnostics := convertParseDiagnostics(doc.Diagnostics())
	if *diagnosticsOnly {
		return writeJSON(stdout, stderr, "mdpp parse", diagnostics, *compact || !*pretty)
	}
	payload := jsonDocument{
		File:        name,
		Root:        convertJSONNode(doc.AST()),
		Frontmatter: doc.Frontmatter(),
		Diagnostics: diagnostics,
		Headings:    doc.Headings(),
		TOC:         doc.TableOfContents(),
	}
	if *includeOutline {
		payload.Outline = doc.Outline(src)
	}
	return writeJSON(stdout, stderr, "mdpp parse", payload, *compact || !*pretty)
}

func runFormat(args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	fs := newFlagSet("fmt", stderr)
	write := fs.Bool("w", false, "write result back to input file")
	fs.BoolVar(write, "write", false, "write result back to input file")
	check := fs.Bool("check", false, "report files that are not formatted")
	diff := fs.Bool("diff", false, "print a simple before/after diff for unformatted files")
	stdinFilepath := fs.String("stdin-filepath", "", "path to use for stdin diagnostics")
	profile := fs.String("profile", "markdown++", `dialect to read: "markdown++" or "gfm"`)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return exitOK
		}
		return exitError
	}
	parseProfile, ok := mdpp.ParseProfileByName(*profile)
	if !ok {
		stdfmt.Fprintf(stderr, "mdpp fmt: unknown profile %q (want markdown++ or gfm)\n", *profile)
		return exitError
	}
	parseOptions := mdpp.ParseOptions{Profile: parseProfile}
	if boolCount(*write, *check, *diff) > 1 {
		stdfmt.Fprintln(stderr, "mdpp fmt: --write, --check, and --diff are mutually exclusive")
		return exitError
	}
	paths := fs.Args()
	if *write {
		if len(paths) == 0 {
			stdfmt.Fprintln(stderr, "mdpp fmt: -w requires at least one file")
			return exitError
		}
		for _, path := range paths {
			if path == "-" {
				stdfmt.Fprintln(stderr, "mdpp fmt: -w cannot be used with stdin")
				return exitError
			}
			changed, err := formatFile(path, parseOptions)
			if err != nil {
				stdfmt.Fprintf(stderr, "mdpp fmt: %v\n", err)
				return exitError
			}
			if changed {
				stdfmt.Fprintln(stdout, path)
			}
		}
		return exitOK
	}

	if len(paths) == 0 {
		paths = []string{"-"}
	}
	changed := false
	for _, path := range paths {
		src, name, err := readInput(path, stdin)
		if err != nil {
			stdfmt.Fprintf(stderr, "mdpp fmt: %v\n", err)
			return exitError
		}
		if path == "-" && *stdinFilepath != "" {
			name = *stdinFilepath
		}
		formatted, err := mdppfmt.FormatWithOptions(src, parseOptions)
		if err != nil {
			stdfmt.Fprintf(stderr, "mdpp fmt: %v\n", err)
			return exitError
		}
		fileChanged := !bytes.Equal(src, formatted)
		changed = changed || fileChanged
		if *check {
			if fileChanged {
				stdfmt.Fprintln(stdout, name)
			}
			continue
		}
		if *diff {
			if fileChanged {
				writeSimpleDiff(stdout, name, src, formatted)
			}
			continue
		}
		// Normal formatting is a source-to-source filter. Always emit the
		// formatted document, including when the input was already canonical;
		// suppressing unchanged input makes repeated pipelines produce an empty
		// document even though formatting succeeded.
		if _, err := stdout.Write(formatted); err != nil {
			stdfmt.Fprintf(stderr, "mdpp fmt: write stdout: %v\n", err)
			return exitError
		}
	}
	if (*check || *diff) && changed {
		return exitFindings
	}
	return exitOK
}

func runLint(args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	fs := newFlagSet("lint", stderr)
	jsonOut := fs.Bool("json", false, "write diagnostics as JSON")
	format := fs.String("format", "text", `output format: "text", "json", or "github"`)
	compact := fs.Bool("compact", false, "write compact JSON")
	minSeverity := fs.String("severity", "", "minimum severity: error, warning, info, hint")
	rulesOnly := fs.String("rules", "", "comma-separated rule allow-list")
	noRules := fs.String("no-rules", "", "comma-separated rule deny-list")
	quiet := fs.Bool("quiet", false, "suppress info and hint diagnostics")
	fs.Bool("no-color", false, "accepted for compatibility; output is currently plain")
	fix := fs.Bool("fix", false, "apply available single-edit fixes to files")
	profile := fs.String("profile", "markdown++", `dialect to read: "markdown++" or "gfm"`)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return exitOK
		}
		return exitError
	}
	parseProfile, ok := mdpp.ParseProfileByName(*profile)
	if !ok {
		stdfmt.Fprintf(stderr, "mdpp lint: unknown profile %q (want markdown++ or gfm)\n", *profile)
		return exitError
	}
	parseOptions := mdpp.ParseOptions{Profile: parseProfile}
	outputFormat := strings.ToLower(*format)
	switch strings.ToLower(*format) {
	case "", "text", "plain", "human":
		outputFormat = "text"
	case "json":
		*jsonOut = true
		outputFormat = "json"
	case "github":
		outputFormat = "github"
	default:
		stdfmt.Fprintf(stderr, "mdpp lint: unknown output format %q\n", *format)
		return exitError
	}
	if *quiet && *minSeverity == "" {
		*minSeverity = "warning"
	}
	minRank, err := parseSeverityRank(*minSeverity)
	if err != nil {
		stdfmt.Fprintf(stderr, "mdpp lint: %v\n", err)
		return exitError
	}
	includeRules := parseRuleSet(*rulesOnly)
	excludeRules := parseRuleSet(*noRules)
	paths := fs.Args()
	if len(paths) == 0 {
		paths = []string{"-"}
	}

	all := make([]jsonLintDiagnostic, 0)
	for _, path := range paths {
		src, name, err := readInput(path, stdin)
		if err != nil {
			stdfmt.Fprintf(stderr, "mdpp lint: %v\n", err)
			return exitError
		}
		doc, err := mdpp.ParseWithOptions(src, parseOptions)
		if err != nil {
			stdfmt.Fprintf(stderr, "mdpp lint: parse %s: %v\n", name, err)
			return exitError
		}
		all = append(all, filterDiagnostics(parseDiagnosticsForLint(name, doc.Diagnostics()), minRank, includeRules, excludeRules)...)
		var fixes []mdpplint.TextEdit
		for _, d := range mdpplint.Lint(doc) {
			diag := jsonLintDiagnostic{
				File:     name,
				Range:    convertRange(d.Range),
				Severity: lintSeverityString(d.Severity),
				Code:     d.Code,
				Message:  d.Message,
				Fix:      convertLintFix(d.Fix),
				Related:  convertLintRelated(d.Related),
			}
			if diagnosticAllowed(diag, minRank, includeRules, excludeRules) {
				all = append(all, diag)
				if d.Fix != nil {
					fixes = append(fixes, *d.Fix)
				}
			}
		}
		if *fix && path != "-" && len(fixes) > 0 {
			fixed, err := applyTextEdits(src, fixes)
			if err != nil {
				stdfmt.Fprintf(stderr, "mdpp lint: fix %s: %v\n", name, err)
				return exitError
			}
			if err := writeFilePreservingMode(path, fixed); err != nil {
				stdfmt.Fprintf(stderr, "mdpp lint: %v\n", err)
				return exitError
			}
		}
	}

	if outputFormat == "json" || *jsonOut {
		if code := writeJSON(stdout, stderr, "mdpp lint", all, *compact); code != exitOK {
			return code
		}
	} else if outputFormat == "github" {
		for _, d := range all {
			writeGitHubDiagnostic(stdout, d)
		}
	} else {
		for _, d := range all {
			stdfmt.Fprintf(stdout, "%s:%d:%d: %s %s: %s\n", d.File, d.Range.StartLine, d.Range.StartCol, d.Severity, d.Code, d.Message)
		}
	}
	if len(all) > 0 {
		return exitFindings
	}
	return exitOK
}

func printUsage(w io.Writer) {
	stdfmt.Fprint(w, `Usage:
  mdpp render [flags] [file]
  mdpp parse --json [file]
  mdpp fmt [--write|--check|--diff] [file...]
  mdpp lint [--json] [file...]
  mdpp version

Use "-" or omit the file argument to read from stdin.
`)
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("mdpp "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func optionalArg(args []string) string {
	if len(args) == 0 {
		return "-"
	}
	return args[0]
}

const maxStdinBytes = 32 << 20

func readInput(path string, stdin io.Reader) ([]byte, string, error) {
	if path == "" || path == "-" {
		src, err := io.ReadAll(io.LimitReader(stdin, maxStdinBytes+1))
		if err != nil {
			return nil, "<stdin>", stdfmt.Errorf("read stdin: %w", err)
		}
		if len(src) > maxStdinBytes {
			return nil, "<stdin>", stdfmt.Errorf("stdin exceeds %d bytes", maxStdinBytes)
		}
		return src, "<stdin>", nil
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, path, stdfmt.Errorf("read %s: %w", path, err)
	}
	return src, path, nil
}

func writeOutput(path string, stdout io.Writer, data []byte) error {
	if path == "" || path == "-" {
		_, err := stdout.Write(data)
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func renderOptions(headingIDs bool, highlight bool, unsafeHTML bool, hardWraps bool, wrapEmoji bool, mathMode string) (mdpp.RenderOptions, error) {
	math, err := parseMathOption(mathMode)
	if err != nil {
		return mdpp.RenderOptions{}, err
	}
	return mdpp.RenderOptions{
		HeadingIDs:     headingIDs,
		HighlightCode:  highlight,
		UnsafeHTML:     unsafeHTML,
		HardWraps:      hardWraps,
		WrapEmoji:      wrapEmoji,
		Math:           math,
		SirenaRenderer: sirenaFenceRenderer,
	}, nil
}

// sirenaFenceRenderer adapts sirena's fence package to mdpp's sirena-free
// SirenaRenderer seam. This is the only place the mdpp CLI imports sirena;
// the mdpp library itself stays dependency-free.
func sirenaFenceRenderer(body string, o mdpp.SirenaFenceOptions) (mdpp.SirenaFenceResult, error) {
	res, err := fence.Render([]byte(body), fence.Options{
		ViewRef:      o.View,
		Theme:        o.Theme,
		Interactive:  o.Interactive,
		StrictBudget: o.StrictBudget,
	})
	if err != nil {
		return mdpp.SirenaFenceResult{}, err
	}
	return mdpp.SirenaFenceResult{
		SVG:         res.SVG,
		Diagnostics: mapSirenaDiagnostics(res.Diagnostics),
	}, nil
}

func mapSirenaDiagnostics(in []sirena.Diagnostic) []mdpp.Diagnostic {
	if len(in) == 0 {
		return nil
	}
	out := make([]mdpp.Diagnostic, len(in))
	for i, d := range in {
		out[i] = mdpp.Diagnostic{
			Code:     d.Code,
			Severity: mapSirenaSeverity(d.Severity),
			Message:  d.Message,
		}
	}
	return out
}

// mapSirenaSeverity translates by name, not value: sirena orders Error=0,
// mdpp orders Info=0, so a numeric cast would invert the scale.
func mapSirenaSeverity(s sirena.Severity) mdpp.Severity {
	switch s {
	case sirena.SeverityError:
		return mdpp.SeverityError
	case sirena.SeverityWarning:
		return mdpp.SeverityWarning
	default:
		return mdpp.SeverityInfo
	}
}

func parseMathOption(mode string) (mdpp.MathOption, error) {
	switch strings.ToLower(mode) {
	case "", "server":
		return mdpp.MathServer, nil
	case "raw":
		return mdpp.MathRaw, nil
	case "omit":
		return mdpp.MathOmit, nil
	default:
		return mdpp.MathServer, stdfmt.Errorf("unknown math mode %q", mode)
	}
}

func formatFile(path string, parseOptions mdpp.ParseOptions) (bool, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return false, stdfmt.Errorf("read %s: %w", path, err)
	}
	formatted, err := mdppfmt.FormatWithOptions(src, parseOptions)
	if err != nil {
		return false, stdfmt.Errorf("%s: %w", path, err)
	}
	if bytes.Equal(src, formatted) {
		return false, nil
	}
	if err := writeFilePreservingMode(path, formatted); err != nil {
		return false, err
	}
	return true, nil
}

func writeFilePreservingMode(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return stdfmt.Errorf("stat %s: %w", path, err)
	}
	// Rename the resolved target rather than replacing a symlink supplied by
	// the caller. This preserves the CLI's existing follow-symlink behavior.
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return stdfmt.Errorf("resolve %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".mdpp-*.tmp")
	if err != nil {
		return stdfmt.Errorf("create temporary file for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		return stdfmt.Errorf("set mode on temporary file for %s: %w", path, err)
	}
	written, err := tmp.Write(data)
	if err != nil {
		return stdfmt.Errorf("write temporary file for %s: %w", path, err)
	}
	if written != len(data) {
		return stdfmt.Errorf("write temporary file for %s: %w", path, io.ErrShortWrite)
	}
	if err := tmp.Sync(); err != nil {
		return stdfmt.Errorf("sync temporary file for %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return stdfmt.Errorf("close temporary file for %s: %w", path, err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return stdfmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

func boolCount(values ...bool) int {
	count := 0
	for _, value := range values {
		if value {
			count++
		}
	}
	return count
}

func writeSimpleDiff(w io.Writer, name string, before []byte, after []byte) {
	stdfmt.Fprintf(w, "--- %s\n+++ %s (formatted)\n@@\n", name, name)
	for _, line := range strings.Split(strings.TrimSuffix(string(before), "\n"), "\n") {
		stdfmt.Fprintf(w, "-%s\n", line)
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(after), "\n"), "\n") {
		stdfmt.Fprintf(w, "+%s\n", line)
	}
}

func parseRuleSet(raw string) map[string]bool {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := map[string]bool{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if part != "" {
			out[strings.ToUpper(part)] = true
		}
	}
	return out
}

func parseSeverityRank(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	switch strings.ToLower(raw) {
	case "error", "err":
		return 4, nil
	case "warning", "warn":
		return 3, nil
	case "info":
		return 2, nil
	case "hint":
		return 1, nil
	default:
		return 0, stdfmt.Errorf("unknown severity %q", raw)
	}
}

func severityRank(sev string) int {
	switch strings.ToLower(sev) {
	case "error":
		return 4
	case "warning":
		return 3
	case "info":
		return 2
	case "hint":
		return 1
	default:
		return 0
	}
}

func filterDiagnostics(in []jsonLintDiagnostic, minRank int, includeRules map[string]bool, excludeRules map[string]bool) []jsonLintDiagnostic {
	if len(in) == 0 {
		return nil
	}
	out := make([]jsonLintDiagnostic, 0, len(in))
	for _, diag := range in {
		if diagnosticAllowed(diag, minRank, includeRules, excludeRules) {
			out = append(out, diag)
		}
	}
	return out
}

func diagnosticAllowed(diag jsonLintDiagnostic, minRank int, includeRules map[string]bool, excludeRules map[string]bool) bool {
	code := strings.ToUpper(diag.Code)
	if minRank > 0 && severityRank(diag.Severity) < minRank {
		return false
	}
	if len(includeRules) > 0 && !includeRules[code] {
		return false
	}
	if len(excludeRules) > 0 && excludeRules[code] {
		return false
	}
	return true
}

func writeGitHubDiagnostic(w io.Writer, d jsonLintDiagnostic) {
	level := "notice"
	if d.Severity == "error" {
		level = "error"
	} else if d.Severity == "warning" {
		level = "warning"
	}
	message := strings.ReplaceAll(d.Message, "\n", " ")
	stdfmt.Fprintf(w, "::%s file=%s,line=%d,col=%d,title=%s::%s\n", level, d.File, d.Range.StartLine, d.Range.StartCol, d.Code, message)
}

func applyTextEdits(src []byte, edits []mdpplint.TextEdit) ([]byte, error) {
	out := append([]byte(nil), src...)
	for i := len(edits) - 1; i >= 0; i-- {
		edit := edits[i]
		if edit.Range.StartByte < 0 || edit.Range.EndByte < edit.Range.StartByte || edit.Range.EndByte > len(out) {
			return nil, stdfmt.Errorf("invalid edit range for %s", edit.NewText)
		}
		next := make([]byte, 0, len(out)-(edit.Range.EndByte-edit.Range.StartByte)+len(edit.NewText))
		next = append(next, out[:edit.Range.StartByte]...)
		next = append(next, edit.NewText...)
		next = append(next, out[edit.Range.EndByte:]...)
		out = next
	}
	return out, nil
}

func writeJSON(stdout io.Writer, stderr io.Writer, context string, value any, compact bool) int {
	var (
		data []byte
		err  error
	)
	if compact {
		data, err = json.Marshal(value)
	} else {
		data, err = json.MarshalIndent(value, "", "  ")
	}
	if err != nil {
		stdfmt.Fprintf(stderr, "%s: json: %v\n", context, err)
		return exitError
	}
	data = append(data, '\n')
	if _, err := stdout.Write(data); err != nil {
		stdfmt.Fprintf(stderr, "%s: write stdout: %v\n", context, err)
		return exitError
	}
	return exitOK
}

type jsonDocument struct {
	File        string                `json:"file"`
	Root        *jsonNode             `json:"root"`
	Frontmatter map[string]any        `json:"frontmatter,omitempty"`
	Diagnostics []jsonParseDiagnostic `json:"diagnostics,omitempty"`
	Outline     []mdpp.OutlineEntry   `json:"outline,omitempty"`
	Headings    []mdpp.Heading        `json:"headings,omitempty"`
	TOC         []mdpp.TOCEntry       `json:"toc,omitempty"`
}

type jsonNode struct {
	Type     string            `json:"type"`
	Literal  string            `json:"literal,omitempty"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Range    jsonRange         `json:"range"`
	Children []*jsonNode       `json:"children,omitempty"`
}

type jsonParseDiagnostic struct {
	Range    jsonRange `json:"range"`
	Severity string    `json:"severity"`
	Code     string    `json:"code"`
	Message  string    `json:"message"`
}

type jsonRange struct {
	StartByte int `json:"start_byte"`
	EndByte   int `json:"end_byte"`
	StartLine int `json:"start_line"`
	StartCol  int `json:"start_col"`
	EndLine   int `json:"end_line"`
	EndCol    int `json:"end_col"`
}

func convertRange(r mdpp.Range) jsonRange {
	return jsonRange{
		StartByte: r.StartByte,
		EndByte:   r.EndByte,
		StartLine: r.StartLine,
		StartCol:  r.StartCol,
		EndLine:   r.EndLine,
		EndCol:    r.EndCol,
	}
}

func convertJSONNode(n *mdpp.Node) *jsonNode {
	if n == nil {
		return nil
	}
	out := &jsonNode{
		Type:    n.Type.String(),
		Literal: n.Literal,
		Attrs:   n.Attrs,
		Range:   convertRange(n.Range),
	}
	if len(n.Children) > 0 {
		out.Children = make([]*jsonNode, 0, len(n.Children))
		for _, child := range n.Children {
			out.Children = append(out.Children, convertJSONNode(child))
		}
	}
	return out
}

func convertParseDiagnostics(in []mdpp.Diagnostic) []jsonParseDiagnostic {
	if len(in) == 0 {
		return nil
	}
	out := make([]jsonParseDiagnostic, 0, len(in))
	for _, d := range in {
		out = append(out, jsonParseDiagnostic{
			Range:    convertRange(d.Range),
			Severity: parseSeverityString(d.Severity),
			Code:     d.Code,
			Message:  d.Message,
		})
	}
	return out
}

type jsonLintDiagnostic struct {
	File     string            `json:"file"`
	Range    jsonRange         `json:"range"`
	Severity string            `json:"severity"`
	Code     string            `json:"code"`
	Message  string            `json:"message"`
	Fix      *jsonTextEdit     `json:"fix,omitempty"`
	Related  []jsonRelatedInfo `json:"related,omitempty"`
}

type jsonTextEdit struct {
	Range   jsonRange `json:"range"`
	NewText string    `json:"newText"`
}

type jsonRelatedInfo struct {
	Range   jsonRange `json:"range"`
	Message string    `json:"message"`
}

func parseDiagnosticsForLint(file string, in []mdpp.Diagnostic) []jsonLintDiagnostic {
	if len(in) == 0 {
		return nil
	}
	out := make([]jsonLintDiagnostic, 0, len(in))
	for _, d := range in {
		out = append(out, jsonLintDiagnostic{
			File:     file,
			Range:    convertRange(d.Range),
			Severity: parseSeverityString(d.Severity),
			Code:     d.Code,
			Message:  d.Message,
		})
	}
	return out
}

func convertLintFix(in *mdpplint.TextEdit) *jsonTextEdit {
	if in == nil {
		return nil
	}
	return &jsonTextEdit{Range: convertRange(in.Range), NewText: in.NewText}
}

func convertLintRelated(in []mdpplint.RelatedInfo) []jsonRelatedInfo {
	if len(in) == 0 {
		return nil
	}
	out := make([]jsonRelatedInfo, 0, len(in))
	for _, r := range in {
		out = append(out, jsonRelatedInfo{Range: convertRange(r.Range), Message: r.Message})
	}
	return out
}

func parseSeverityString(sev mdpp.Severity) string {
	switch sev {
	case mdpp.SeverityInfo:
		return "info"
	case mdpp.SeverityWarning:
		return "warning"
	case mdpp.SeverityError:
		return "error"
	default:
		return "unknown"
	}
}

func lintSeverityString(sev mdpplint.Severity) string {
	switch sev {
	case mdpplint.SeverityError:
		return "error"
	case mdpplint.SeverityWarning:
		return "warning"
	case mdpplint.SeverityInfo:
		return "info"
	case mdpplint.SeverityHint:
		return "hint"
	default:
		return "unknown"
	}
}
