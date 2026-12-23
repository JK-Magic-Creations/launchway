package delivery_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// notEnforced is the one sentence that says what a freeze, window or approval rule does today. Nothing on a deploy path asks
// delivery.Admit yet. The slice "admit" makes it ask, and changes this test and the contract together: the sentence goes, and the
// texts may then say what the rules hold.
const notEnforced = "Freezes, windows and approval rules are not enforced yet: they are recorded and shown, and the check previews " +
	"what freezes and windows would refuse, but no deployment is held by them and no change record is made."

// promisesAHold matches wording that says a rule stops or delays a real launch.
var promisesAHold = regexp.MustCompile(`(?i)\bno launch (to|is allowed)|\btakes no launch|\blaunches? (are|is) (held|frozen|refused|allowed)|` +
	`\blets launches go|\blaunches go\b|\bmust approve\b|\bwaits for (its|the) Clearance|\bheld by the approval step|\bchange wait for`)

func TestTheContractClaimsNoHoldThatNothingEnforces(t *testing.T) {
	raw, err := os.ReadFile("contract.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	// The texts that speak of a freeze, window or approval rule, each of which carries the sentence.
	must := map[string]bool{
		"tags.delivery": false, "deliveryCreateEnvironment": false, "deliveryProtectEnvironment": false, "deliveryCheckEnvironment": false,
		"deliverySetDefaults": false, "deliveryListFreezes": false, "deliveryCreateFreeze": false, "deliveryLiftFreeze": false,
		"DeliveryWindow": false, "DeliveryEffective": false, "DeliveryEnvironment": false, "DeliveryEnvironmentNew": false,
		"DeliveryProtectionChange": false, "DeliveryDefaults": false, "DeliveryFreeze": false, "DeliveryFreezeNew": false,
		"DeliveryAdmission": false,
	}
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch x := v.(type) {
		case map[string]any:
			name := key
			if id, ok := x["operationId"].(string); ok {
				name = id
			}
			if x["name"] == "delivery" {
				name = "tags.delivery"
			}
			if d, ok := x["description"].(string); ok {
				if m := promisesAHold.FindString(d); m != "" {
					t.Errorf("%s says %q, and nothing enforces it (the slice admit changes this test and the text together)", name, m)
				}
				if _, listed := must[name]; listed && strings.HasSuffix(d, notEnforced) {
					must[name] = true
				}
			}
			for k, child := range x {
				walk(k, child)
			}
		case []any:
			for _, child := range x {
				walk(key, child)
			}
		}
	}
	walk("", doc)
	for name, said := range must {
		if !said {
			t.Errorf("the description of %s does not end with %q", name, notEnforced)
		}
	}
}
