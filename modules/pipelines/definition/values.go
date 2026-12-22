package definition

// The values of the tree a body is kept in, read back by their type. A value of another type, or none, reads as the empty one.

func textValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func boolValue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func intValue(v any) int {
	if n, ok := v.(int); ok {
		return n
	}
	return 0
}

func listValue(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

func mapValue(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}
