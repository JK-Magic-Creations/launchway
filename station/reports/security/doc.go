// Package security reads what security tools leave behind a step: the SARIF
// 2.1.0 reports of code scanners, and CycloneDX parts lists (parts.go).
//
// # Findings
//
// ParseFindings reads the SARIF 2.1.0 reports that code scanners write
// (gitleaks, trufflehog, semgrep, CodeQL, bandit, hadolint, trivy,
// govulncheck and others) and turns them into a list of findings.
//
// The files come from whoever can push code, so they are treated as hostile:
// memory and nesting are bounded, counts written in the file are never
// trusted (a rule index is checked, never followed blindly), and the whole
// parse has a time limit. When a file is only partly readable, the findings
// read so far are returned with a warning instead of an error.
//
// # Severity
//
// Each finding gets one of five severities, decided by the first of these
// that gives an answer (the same table is in SeverityTable):
//
//  1. A numeric "security-severity" property (a number or a string such as
//     "9.8") on the result, else on its rule, the way CodeQL and trivy write
//     CVSS scores: 9.0 and over is critical, 7.0 high, 4.0 medium, 0.1 low.
//     0, a negative number or anything unreadable falls through.
//  2. The tool's own severity word: the result's "issue_severity" or
//     "severity" property (bandit and others), else a rule tag that is
//     exactly CRITICAL, HIGH, MEDIUM or LOW (trivy), in any case. "moderate"
//     counts as medium; "info", "informational" and "negligible" as low.
//  3. The SARIF level: the result's level, else its rule's
//     defaultConfiguration.level, else "warning" (the SARIF default):
//     error is high, warning medium, note low, none unknown.
//  4. A secret finding is never below high.
//
// # Secrets
//
// A finding is a secret finding when its tool is a secret scanner (gitleaks,
// trufflehog, detect-secrets, ggshield, talisman, secretlint, kingfisher,
// noseyparker, whispers: the name only has to contain one of these words)
// or its rule's id, name, short description or tags mention a secret,
// password, passwd, credential, private key, API key, access key or token,
// or carry the CWE for hard-coded credentials (CWE-798, CWE-259, CWE-321).
// Over-classifying is the safe direction.
//
// Code snippets (region.snippet, contextRegion) are never read, for any
// finding: the source is in Git anyway, and a snippet from a secret rule is
// the secret. A secret finding's message is replaced by a fixed text built
// from the rule's own description, and every message is passed through
// Mask, which hides anything shaped like a key or token.
//
// # Fingerprints
//
// Each finding has a fingerprint that stays the same across runs, so a
// server can tell new findings from ones still there and ones fixed. It is
// the first 16 bytes, in hex, of a SHA-256 over the tool (lower-cased), the
// rule id and the file, followed either by the result's partial
// fingerprints and fingerprints (when it has real ones, such as CodeQL's
// primaryLocationLineHash) or by the start line and the masked message.
// Partial fingerprints do not change when code moves up or down a file;
// line-based fingerprints do, so a finding whose code moved shows as fixed
// and new again. Placeholder values ("requires login", which semgrep writes
// without a login, or a value every result in the file shares) are ignored.
// When two findings in one file would get the same fingerprint, the second
// gets "#2" added to its input, the third "#3", in file order.
//
// # Parts lists
//
// ParsePartsList reads a CycloneDX JSON software bill of materials and turns
// it into a flat list of components with their licences. Only the top-level
// "components" list is read, with the components nested inside them (to
// MaxDepth); metadata.component, which describes the thing the list is about
// rather than what it contains, is not counted, and neither are services,
// dependencies or vulnerabilities. Nothing is deduplicated. A parts list is
// treated as hostile the same way a findings report is.
//
// # Reading JSON
//
// encoding/json's Decoder is not used for the structure because it cannot
// skip one bad element of an array and carry on: an element nested too
// deeply, or broken part-way, stops the whole decoder, and Decode buffers an
// element completely before anything can check its depth. The scanner here
// (json_scan.go) walks the bytes itself, keeps only a bit per nesting level,
// looks at the deadline as it goes, and hands each element's bytes to the
// caller, who checks the depth it reports and then decodes the element into a
// small typed struct.
package security
