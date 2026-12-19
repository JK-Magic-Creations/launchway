package faces

// asMap returns v as an object, or nil when it is not one.
func asMap(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m
}

// asList returns v as a list, or nil when it is not one.
func asList(v any) []any {
	l, ok := v.([]any)
	if !ok {
		return nil
	}
	return l
}

// asText returns v as text, or "" when it is not text.
func asText(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}
