package verdict

import (
	"fmt"
	"strings"
)

func (o Outcome) approval() bool { return o.Bootstrap || len(o.Changed) > 0 }

// Decide gives the exit status of an outcome, in the order of the contract:
//   - 4 when the base's gates ran and failed (not an integrity failure), a protected path changed, the change's own
//     gates pass and the comparison ran;
//   - 1 when the verdict failed, or the comparison could not read the trees (its own failure, never a loosening);
//   - 1 when the change's own gates failed;
//   - 3 when a protected path changed or this is the bootstrap;
//   - 0 otherwise.
func Decide(o Outcome) Decision {
	if o.Compared == CompareFailed && !o.Bootstrap {
		o.Verdict, o.FailKind = false, Integrity
		o.Reason = "the comparison of the protected files could not run: it could not read the trees"
		o.Own = OwnFail
	}
	ran := o.Compared == NothingLoosened || o.Compared == Loosened
	if !o.Bootstrap && !o.Verdict && o.FailKind == Gates && o.approval() && o.Own == OwnPass && ran {
		return Decision{Status: ApproveDespite, Despite: true,
			Message: "OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING (bin/judge-summary.json)"}
	}
	if !o.Bootstrap && !o.Verdict {
		return Decision{Status: Fail, Message: "FAIL: " + o.Reason}
	}
	if o.Own == OwnFail {
		return Decision{Status: Fail, Message: "FAIL: the change's own gates failed"}
	}
	if o.approval() {
		v := "pass"
		if o.Bootstrap {
			v = "none"
		}
		return Decision{Status: Approve, Message: fmt.Sprintf("OWNER APPROVAL REQUIRED: the verdict is %s and the protected paths above changed (bin/judge-summary.json)", v)}
	}
	return Decision{Status: Pass, Message: "pass: no protected path changed and the gates of the base pass"}
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// Summary is bin/judge-summary.json, in the layout the shell judge writes. It is for people; the exit status and the
// diff the platform computes itself are the evidence.
func Summary(o Outcome, d Decision, base, head string) []byte {
	verdict := "none"
	if !o.Bootstrap {
		verdict = "fail"
		if o.Verdict && o.Compared != CompareFailed {
			verdict = "pass"
		}
	}
	own := map[Own]string{OwnSkipped: "skipped", OwnPass: "pass", OwnFail: "fail"}[o.Own]
	if !o.Bootstrap && o.Compared == CompareFailed {
		own = "fail"
	}
	quoted := make([]string, 0, len(o.Changed))
	for _, c := range o.Changed {
		quoted = append(quoted, `"`+strings.NewReplacer(`\`, "?", `"`, "?").Replace(Visible([]byte(c)))+`"`)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "{\n  \"verdict\": %q,\n  \"own_check\": %q,\n  \"bootstrap\": %q,\n  \"approval_required\": %q,\n"+
		"  \"approve_despite_failing_base\": %q,\n  \"base\": %q,\n  \"head\": %q,\n  \"protected_changed\": [%s]\n}\n",
		verdict, own, yesNo(o.Bootstrap), yesNo(o.approval()), yesNo(d.Despite), base, head, strings.Join(quoted, ","))
	return []byte(b.String())
}
