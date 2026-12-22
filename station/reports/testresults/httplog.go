package testresults

import (
	"regexp"
	"strconv"
	"strings"
)

// Karate logs each HTTP call a step makes like this (1.x; 2.x adds the
// method and URL to the status line and a summary at the end):
//
//	00:52:40.490 request:
//	1 > GET http://127.0.0.1:8099/users/1
//	1 > Host: 127.0.0.1:8099
//	<request body lines>
//
//	00:52:40.528 response time in milliseconds: 36
//	1 < 200
//	1 < content-type: application/json
//	<response body lines>
//
// parseHTTPLog reads the first exchange of such a log into an HTTPExchange.
// A step that made several calls keeps only the first one as its HTTP; the
// whole log (with credentials hidden) stays in the step's Text.

var (
	reHTTPRequest  = regexp.MustCompile(`^(\d+) > ([A-Za-z]+) (\S+)\s*$`)
	reHTTPReqHead  = regexp.MustCompile(`^(\d+) > ([^:\s][^:]*):\s?(.*)$`)
	reHTTPStatus   = regexp.MustCompile(`^(\d+) < (\d{3})(?: ([A-Za-z]+) (\S+))?\s*$`)
	reHTTPRespHead = regexp.MustCompile(`^(\d+) < ([^:\s][^:]*):\s?(.*)$`)
	reHTTPTime     = regexp.MustCompile(`response time in milliseconds: ([\d.]+)`)
	reHTTPStamp    = regexp.MustCompile(`^\d\d:\d\d:\d\d\.\d+ `)
	reHTTPSummary  = regexp.MustCompile(`^\d{3} \((\d+) ms\)$`)
	reHTTPLogLine  = regexp.MustCompile(`(?m)^\d+ > [A-Za-z]+ \S`)
)

// looksLikeHTTPLog says whether a text holds a Karate request line.
func looksLikeHTTPLog(s string) bool {
	return reHTTPLogLine.MatchString(s[:min(len(s), 64<<10)])
}

const maxHTTPLogLines = 100000

func parseHTTPLog(s string) *HTTPExchange {
	h := &httpLog{reqB: headBuf{max: 4 * MaxHTTPBody}, respB: headBuf{max: 4 * MaxHTTPBody}}
	for lines := 0; s != "" && lines < maxHTTPLogLines; lines++ {
		var line string
		line, s, _ = strings.Cut(s, "\n")
		line = strings.TrimSuffix(line, "\r")
		if len(line) > 1<<20 {
			continue
		}
		if !h.read(line) {
			break
		}
	}
	return h.exchange()
}

// The parts of an exchange a log line can belong to.
const (
	httpNone = iota
	httpReqHead
	httpReqBody
	httpRespHead
	httpRespBody
)

// httpLog is the first exchange of a log as it is read.
type httpLog struct {
	state       int
	ex          HTTPExchange
	reqB, respB headBuf
}

// read takes one line; it returns false at a second exchange, since only the
// first is kept.
func (h *httpLog) read(line string) bool {
	if m := reHTTPRequest.FindStringSubmatch(line); m != nil {
		if h.state != httpNone {
			return false
		}
		h.ex.Method = cleanName(strings.ToUpper(m[2]), maxMethodBytes)
		h.ex.URL = cutHead(HideURLCredentials(cleanName(m[3], 4*MaxURLBytes)), MaxURLBytes, false)
		h.state = httpReqHead
		return true
	}
	if h.state == httpNone || h.statusLine(line) || h.timeLine(line) {
		return true
	}
	if strings.HasSuffix(strings.TrimSpace(line), "request:") || reHTTPStamp.MatchString(line) {
		return true
	}
	switch h.state {
	case httpReqHead, httpReqBody:
		h.requestLine(line)
	case httpRespHead, httpRespBody:
		h.responseLine(line)
	}
	return true
}

func (h *httpLog) statusLine(line string) bool {
	m := reHTTPStatus.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	// The pattern allows three digits only, so this cannot fail.
	if code, err := strconv.Atoi(m[2]); err == nil {
		h.ex.Status = code
	}
	h.state = httpRespHead
	return true
}

func (h *httpLog) timeLine(line string) bool {
	m := reHTTPTime.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	h.ex.DurationMs = msToMs(jsonNumber(m[1]))
	if h.state == httpReqHead || h.state == httpReqBody {
		h.state = httpRespHead // the response follows
	}
	return true
}

func (h *httpLog) requestLine(line string) {
	if h.state == httpReqHead {
		if m := reHTTPReqHead.FindStringSubmatch(line); m != nil {
			h.ex.RequestHeaders = addHeader(h.ex.RequestHeaders, m[2], m[3])
			return
		}
		if strings.TrimSpace(line) == "" {
			return
		}
	}
	h.state = httpReqBody
	h.reqB.writeString(line + "\n")
}

func (h *httpLog) responseLine(line string) {
	if h.state == httpRespHead {
		if m := reHTTPRespHead.FindStringSubmatch(line); m != nil {
			h.ex.ResponseHeaders = addHeader(h.ex.ResponseHeaders, m[2], m[3])
			return
		}
		if strings.TrimSpace(line) == "" {
			return
		}
	}
	h.state = httpRespBody
	h.respB.writeString(line + "\n")
}

// exchange finishes what was read, or nil if no request was.
func (h *httpLog) exchange() *HTTPExchange {
	if h.ex.Method == "" {
		return nil
	}
	h.ex.RequestBody = cleanBlock(string(h.reqB.b), MaxHTTPBody, h.reqB.over)
	h.ex.ResponseBody = cleanBlock(h.withoutSummary(string(h.respB.b)), MaxHTTPBody, h.respB.over)
	return &h.ex
}

// withoutSummary drops the "POST http://...\n201 (6 ms)" Karate 2 ends the
// log with, taking the duration from it if none was given.
func (h *httpLog) withoutSummary(resp string) string {
	t := strings.TrimRight(resp, "\n ")
	if t == "" {
		return resp
	}
	ls := strings.Split(t, "\n")
	n := len(ls)
	if n < 2 {
		return resp
	}
	m := reHTTPSummary.FindStringSubmatch(strings.TrimSpace(ls[n-1]))
	if m == nil || !strings.HasPrefix(ls[n-2], h.ex.Method+" ") {
		return resp
	}
	if h.ex.DurationMs == 0 {
		h.ex.DurationMs = msToMs(jsonNumber(m[1]))
	}
	return strings.Join(ls[:n-2], "\n")
}

// addHeader adds a header with credentials hidden, within MaxHeaders and
// MaxHeaderBytes.
func addHeader(hs []Header, name, value string) []Header {
	if len(hs) >= MaxHeaders {
		return hs
	}
	n := cleanName(name, MaxHeaderBytes/2)
	if n == "" {
		return hs
	}
	v := HideCredentials(n, cleanName(value, 4*MaxHeaderBytes))
	v = cutHead(v, MaxHeaderBytes-len(n), false)
	return append(hs, Header{Name: n, Value: v})
}

// hideHTTPLogCredentials hides the credentials in a Karate HTTP log: the
// values of credential headers, and credentials in URLs.
func hideHTTPLogCredentials(s string) string {
	if !strings.Contains(s, " > ") && !strings.Contains(s, " < ") && !strings.Contains(s, "://") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for s != "" {
		line := s
		nl := ""
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			line, s, nl = s[:i], s[i+1:], "\n"
		} else {
			s = ""
		}
		b.WriteString(hideLine(line))
		b.WriteString(nl)
	}
	return b.String()
}

func hideLine(line string) string {
	for _, re := range []*regexp.Regexp{reHTTPReqHead, reHTTPRespHead} {
		if len(line) < 1<<16 {
			if m := re.FindStringSubmatchIndex(line); m != nil {
				name := line[m[4]:m[5]]
				if sensitiveHeader(name) && m[7] > m[6] {
					return line[:m[6]] + hidden
				}
			}
		}
	}
	if !strings.Contains(line, "://") {
		return line
	}
	fields := strings.Split(line, " ")
	for i, f := range fields {
		if strings.Contains(f, "://") {
			fields[i] = HideURLCredentials(f)
		}
	}
	return strings.Join(fields, " ")
}
