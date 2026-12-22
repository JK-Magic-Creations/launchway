package testresults

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
)

// The format is always told from the content, never from the file name:
//
//   - XML by its root element: <testsuites> or <testsuite> (JUnit),
//     <testng-results> (TestNG), <test-run> (NUnit 3), <assemblies> or
//     <assembly> (xUnit.net v2), <TestRun> (TRX), <robot> (Robot Framework)
//   - JSON by its shape: an array of features with elements (Cucumber),
//     an object with config and suites (Playwright), with results.tool and
//     results.tests (CTRF), with stats and results (mochawesome), with
//     featureName or scenarioResults (Karate), and lines of {"Action": ...}
//     (go test -json)
//   - text whose first line is "TAP version", a plan (1..N) or a test line
//     (ok / not ok) is TAP

const knownRoots = "<testsuites>, <testsuite>, <testng-results>, <test-run>, <assemblies>, <TestRun>, <robot>"

const knownJSON = "Cucumber (an array of features), Karate (scenarioResults), Playwright (config and suites), CTRF (results.tool and results.tests), mochawesome (stats and results), go test -json"

// Parse detects the format from the content (never the file name) and
// parses it.
func Parse(ctx context.Context, data []byte, lim Limits) (*Report, error) {
	lim = lim.withDefaults()
	dl, cancel := newDeadline(ctx, lim.Timeout)
	defer cancel()
	if dl.expired() {
		return nil, dl.stopError()
	}

	if len(data) == 0 {
		return nil, notReport("the file is empty")
	}
	body := bytes.TrimPrefix(data, []byte(utf8BOM))
	i := 0
	for i < len(body) && isSpace(body[i]) {
		i++
	}
	if i == len(body) {
		return nil, notReport("the file holds only white space")
	}
	body = body[i:]
	switch body[0] {
	case '<':
		return parseXML(dl, body, lim)
	case '{', '[':
		return parseJSON(dl, body, lim)
	}
	if looksLikeTAP(body) {
		return parseTAP(dl, body, lim)
	}
	// go test -json output often starts with a few lines from standard
	// error ("go: downloading ..."), so look for an event line near the
	// start before giving up.
	if jsonLineNearStart(body) {
		r, err := parseGoTest(dl, body, lim)
		if !errors.Is(err, ErrNotReport) {
			return r, err
		}
	}
	return nil, notReport("the content is not XML, JSON or TAP (it starts with %s)", snippet(body))
}

// jsonLineNearStart says whether a line in the first 64 KiB starts with
// {" the way every go test -json event does.
func jsonLineNearStart(b []byte) bool {
	b = b[:min(len(b), 64<<10)]
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return false
		}
		b = b[i+1:]
		if bytes.HasPrefix(bytes.TrimLeft(b, " \t\r"), []byte(`{"`)) {
			return true
		}
	}
}

// parseXML reads up to the root element and hands the rest to the reader
// for that root.
func parseXML(dl *deadline, data []byte, lim Limits) (*Report, error) {
	kind, err := declaredEncoding(data)
	if err != nil {
		return nil, err
	}
	clean := prepareXML(dl, data, kind == encLatin1)
	if clean == nil {
		return nil, dl.stopError()
	}
	d := xml.NewDecoder(bytes.NewReader(clean))
	d.Strict = true
	d.CharsetReader = charsetReader
	root, err := rootElement(dl, d)
	if err != nil {
		return nil, err
	}
	switch root.Name.Local {
	case "testsuites", "testsuite":
		return parseJUnit(dl, d, root, lim)
	case "testng-results":
		return parseTestNG(dl, d, root, lim)
	case "test-run":
		return parseNUnit(dl, d, root, lim)
	case "assemblies", "assembly":
		return parseXUnit(dl, d, root, lim)
	case "TestRun":
		if ns := root.Name.Space; ns == "" || strings.Contains(ns, "TeamTest") {
			return parseTRX(dl, d, root, lim)
		}
	case "robot":
		return parseRobot(dl, d, root, lim)
	}
	return nil, notReport("the XML's root element is <%s>; known roots are %s", cleanName(root.Name.Local, 60), knownRoots)
}

// rootElement reads up to the root element.
func rootElement(dl *deadline, d *xml.Decoder) (xml.StartElement, error) {
	for {
		if dl.tick() {
			return xml.StartElement{}, dl.stopError()
		}
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return xml.StartElement{}, notReport("the XML has no root element")
		}
		if err != nil {
			line, msg := xmlErrorText(d, err)
			return xml.StartElement{}, notReport("the XML could not be read (line %d: %s)", line, msg)
		}
		if t, ok := tok.(xml.StartElement); ok {
			return t.Copy(), nil
		}
	}
}

// parseJSON tells the JSON formats apart by their shape.
func parseJSON(dl *deadline, data []byte, lim Limits) (*Report, error) {
	end, how := skipValue(data, 0, lim.MaxDepth)
	rest := bytes.TrimSpace(data[min(end, len(data)):])
	if data[0] == '{' && how == jsonOK && len(rest) > 0 {
		// More than one value: lines of JSON, as go test -json and Karate
		// 2 (karate-events.jsonl) write.
		if isKarateEvents(data[:end], lim.MaxDepth) {
			return parseKarateEvents(dl, data, lim)
		}
		return parseGoTest(dl, data, lim)
	}
	if how == jsonBad {
		return nil, notReport("the JSON could not be read (it starts with %s)", snippet(data))
	}
	if how == jsonOK && len(rest) > 0 {
		return nil, notReport("the file holds more than one JSON value")
	}
	if data[0] == '[' {
		return parseJSONArray(dl, data, lim)
	}
	return parseJSONObject(dl, data, lim)
}

// parseJSONObject tells the JSON formats that are one object apart by its
// keys.
func parseJSONObject(dl *deadline, data []byte, lim Limits) (*Report, error) {
	keys := map[string][]byte{}
	var order []string
	topHow, _ := jsonFields(data, lim.MaxDepth, func(k string, v []byte, _ jsonEnd) bool {
		if _, ok := keys[k]; !ok {
			keys[k] = v
			order = append(order, k)
		}
		return len(order) < 1000
	})
	has := func(k string) bool { _, ok := keys[k]; return ok }
	switch {
	case has("Action"):
		return parseGoTest(dl, data, lim)
	case has("config") && has("suites"):
		return parsePlaywright(dl, data, lim)
	case has("scenarioResults"):
		return parseKarate(dl, data, lim)
	case has("results"):
		if parse := resultsParser(keys["results"], has("stats"), lim); parse != nil {
			return parse(dl, data, lim)
		}
	}
	if topHow == jsonBad {
		return nil, notReport("the JSON could not be read (it starts with %s)", snippet(data))
	}
	if topHow == jsonDeep {
		return nil, jsonEndError(jsonDeep, lim.MaxDepth)
	}
	return nil, notReport("the JSON object has %s; known JSON reports are %s", describeKeys(order), knownJSON)
}

// resultsParser picks the reader of an object with a "results" member: CTRF
// or mochawesome, or nil for neither.
func resultsParser(res []byte, hasStats bool, lim Limits) func(*deadline, []byte, Limits) (*Report, error) {
	switch jsonKind(res) {
	case '{':
		inner := jsonObject(res, lim.MaxDepth-1, true)
		_, tool := inner["tool"]
		_, tests := inner["tests"]
		if tool && tests {
			return parseCTRF
		}
	case '[':
		if hasStats {
			return parseMochawesome
		}
	}
	return nil
}

// describeKeys names the first few keys of an object for an error.
func describeKeys(keys []string) string {
	if len(keys) == 0 {
		return "no keys"
	}
	var sb strings.Builder
	sb.WriteString("keys ")
	for i, k := range keys {
		if i == 3 {
			sb.WriteString(", …")
			break
		}
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(strconv.Quote(cleanName(k, 24)))
	}
	return sb.String()
}

// parseJSONArray handles a JSON document that is an array: Cucumber.
func parseJSONArray(dl *deadline, data []byte, lim Limits) (*Report, error) {
	var first []byte
	firstHow, _ := jsonElemsPartial(data, lim.MaxDepth, func(e []byte) bool {
		first = e
		return false
	})
	if first == nil {
		switch firstHow {
		case jsonOK:
			// [] is what Cucumber writes when there were no features.
			return parseCucumber(dl, data, lim)
		case jsonDeep:
			return nil, jsonEndError(jsonDeep, lim.MaxDepth)
		}
		return nil, notReport("the JSON array ends before its first element")
	}
	if jsonKind(first) == '{' {
		m := jsonObject(first, lim.MaxDepth-1, true)
		_, hasElements := m["elements"]
		_, hasURI := m["uri"]
		_, hasKeyword := m["keyword"]
		if hasElements || (hasURI && hasKeyword) {
			return parseCucumber(dl, data, lim)
		}
		var keys []string
		jsonFields(first, lim.MaxDepth-1, func(k string, _ []byte, _ jsonEnd) bool {
			keys = append(keys, k)
			return len(keys) < 4
		})
		return nil, notReport("the JSON is an array of objects with %s, not Cucumber features; known JSON reports are %s", describeKeys(keys), knownJSON)
	}
	return nil, notReport("the JSON is an array, but not of Cucumber features; known JSON reports are %s", knownJSON)
}
