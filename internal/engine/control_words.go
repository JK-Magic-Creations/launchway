package engine

import "github.com/jk-magic-creations/launchway/internal/pipeline"

func whoOf(cs *CommandState) string {
	switch cs.Origin {
	case OriginStep:
		return "step " + cs.Step
	case OriginPauses:
		return "step " + cs.Step + " (pauses: promote)"
	}
	return cs.Actor
}

func stateWords(cs *CommandState) string {
	if cs.State == CommandTaken {
		return "taken it"
	}
	return "not taken it yet"
}

func verbOf(action string) string {
	if action == pipeline.ActionPromoteFull {
		return "full promotion"
	}
	return action
}
