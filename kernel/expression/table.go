package expression

import (
	"fmt"
	"sort"

	"cel.dev/cel-go/cel"
)

// The closed table of functions. Every function, operator and macro an expression can call, whether it is
// cel-go's or this package's, is one overload with one id, and each id is named here, under the version of the
// language it belongs to. An overload that is not on the table of a version does not run in that version: the
// environment is refused when it is built, and a test lists every overload of the environment and fails when
// one is missing from the table or the table names one that is gone. A new function therefore cannot reach an
// expression by being added to a library.
//
// The table says one thing about each overload: what the call makes, so that the evaluation can count the
// bytes it has made in all (see meter).

// made is what a call makes.
type made int

const (
	// madeFixed is a call whose answer is a number, a flag, a time or another value of fixed size.
	madeFixed made = iota
	// madeShared is a call whose answer is a value that already existed (an element, a field, its own argument),
	// so it makes nothing but a small header.
	madeShared
	// madeEntries is a call that makes a new list or map out of values that already existed (it sorts, reverses,
	// slices, zips, takes the keys): it makes the entries of its answer, not the text they hold.
	madeEntries
	// madeGrown is a call that makes a new list out of values that already existed by adding to it as it goes (it
	// flattens), so what it holds is up to twice what it needs: it makes two entries' worth for each entry of its answer.
	madeGrown
	// madeFresh is a call that makes new text, bytes, a list or a map, as large as its answer.
	madeFresh
)

// languageTable is the table of each version of the language. A version is added here, and the one before it is
// kept, when a function changes what it answers (see LibraryVersion).
func languageTable(version int) map[string]made {
	switch version {
	case 1:
		return tableVersion1()
	}
	return nil
}

// extendTable is the table of a later version built from the one before it: every overload of base stays as it was,
// and changes adds overloads or says that an existing id now makes something else. The earlier table is not touched,
// so the two versions exist side by side.
func extendTable(base, changes map[string]made) map[string]made {
	out := make(map[string]made, len(base)+len(changes))
	for id, kind := range base {
		out[id] = kind
	}
	for id, kind := range changes {
		out[id] = kind
	}
	return out
}

// tableVersion1 builds the table of version 1 from the three lists below.
func tableVersion1() map[string]made {
	out := map[string]made{}
	for kind, ids := range map[made][]string{madeFixed: fixedV1(), madeShared: sharedV1(), madeFresh: freshV1(), madeEntries: entriesV1(), madeGrown: grownV1()} {
		for _, id := range ids {
			out[id] = kind
		}
	}
	return out
}

// fixedV1 are the overloads of version 1 that make a value of fixed size.
func fixedV1() []string {
	return []string{
		"keyread_A", "list_allMatch_string", "list_anyMatch_string", "list_countMatch_string", "path_inside_string_string",
		"add_double", "add_duration_duration", "add_duration_timestamp", "add_int64", "add_timestamp_duration",
		"add_uint64", "bytes_size", "contains_string", "divide_double", "divide_int64", "divide_uint64",
		"double_to_int64", "double_to_uint64", "duration_to_hours", "duration_to_int64",
		"duration_to_milliseconds", "duration_to_minutes", "duration_to_seconds", "ends_with_string", "equals",
		"greater_bool", "greater_bytes", "greater_double", "greater_double_int64", "greater_double_uint64",
		"greater_duration", "greater_equals_bool", "greater_equals_bytes", "greater_equals_double",
		"greater_equals_double_int64", "greater_equals_double_uint64", "greater_equals_duration",
		"greater_equals_int64", "greater_equals_int64_double", "greater_equals_int64_uint64",
		"greater_equals_string", "greater_equals_timestamp", "greater_equals_uint64",
		"greater_equals_uint64_double", "greater_equals_uint64_int64", "greater_int64", "greater_int64_double",
		"greater_int64_uint64", "greater_string", "greater_timestamp", "greater_uint64", "greater_uint64_double",
		"greater_uint64_int64", "in_list", "in_map", "int64_to_double", "int64_to_timestamp", "int64_to_uint64",
		"less_bool", "less_bytes", "less_double", "less_double_int64", "less_double_uint64", "less_duration",
		"less_equals_bool", "less_equals_bytes", "less_equals_double", "less_equals_double_int64",
		"less_equals_double_uint64", "less_equals_duration", "less_equals_int64", "less_equals_int64_double",
		"less_equals_int64_uint64", "less_equals_string", "less_equals_timestamp", "less_equals_uint64",
		"less_equals_uint64_double", "less_equals_uint64_int64", "less_int64", "less_int64_double",
		"less_int64_uint64", "less_string", "less_timestamp", "less_uint64", "less_uint64_double",
		"less_uint64_int64", "list_double_mean", "list_double_median", "list_double_sum", "list_hasAll_list",
		"list_hasAny_list", "list_hasExactly_list", "list_hasOnly_list", "list_int_mean", "list_int_median",
		"list_int_sum", "list_sets_contains_list", "list_sets_equivalent_list", "list_sets_intersects_list",
		"list_size", "list_uint_mean", "list_uint_median", "list_uint_sum", "logical_and", "logical_not",
		"logical_or", "map_size", "matches_string_string", "math_abs_double", "math_abs_int", "math_abs_uint",
		"math_bitAnd_int_int", "math_bitAnd_uint_uint", "math_bitNot_int_int", "math_bitNot_uint_uint",
		"math_bitOr_int_int", "math_bitOr_uint_uint", "math_bitShiftLeft_int_int", "math_bitShiftLeft_uint_int",
		"math_bitShiftRight_int_int", "math_bitShiftRight_uint_int", "math_bitXor_int_int",
		"math_bitXor_uint_uint", "math_ceil_double", "math_floor_double", "math_isFinite_double",
		"math_isInf_double", "math_isNaN_double", "math_@max_double", "math_@max_double_double",
		"math_@max_double_int", "math_@max_double_uint", "math_@max_int", "math_@max_int_double",
		"math_@max_int_int", "math_@max_int_uint", "math_@max_list_double", "math_@max_list_int",
		"math_@max_list_uint", "math_@max_uint", "math_@max_uint_double", "math_@max_uint_int",
		"math_@max_uint_uint", "math_@min_double", "math_@min_double_double", "math_@min_double_int",
		"math_@min_double_uint", "math_@min_int", "math_@min_int_double", "math_@min_int_int",
		"math_@min_int_uint", "math_@min_list_double", "math_@min_list_int", "math_@min_list_uint",
		"math_@min_uint", "math_@min_uint_double", "math_@min_uint_int", "math_@min_uint_uint",
		"math_round_double", "math_sign_double", "math_sign_int", "math_sign_uint", "math_sqrt_double",
		"math_sqrt_int", "math_sqrt_uint", "math_trunc_double", "modulo_int64", "modulo_uint64",
		"multiply_double", "multiply_int64", "multiply_uint64", "negate_double", "negate_int64", "not_equals",
		"__not_strictly_false__", "not_strictly_false", "optional_hasValue", "optional_hasValue_value",
		"optional_list_optindex_optional_int", "optional_map_optindex_optional_value",
		"semver_compare_string_string", "semver_satisfies_string_string", "size_bytes", "size_list", "size_map",
		"size_string", "starts_with_string", "string_globMatch_string", "string_index_of_string",
		"string_index_of_string_int", "string_last_index_of_string", "string_last_index_of_string_int",
		"string_matches_string", "string_parseTime_string", "string_size", "string_to_bool", "string_to_double",
		"string_to_duration", "string_to_int64", "string_to_timestamp", "string_to_uint64", "subtract_double",
		"subtract_duration_duration", "subtract_int64", "subtract_timestamp_duration",
		"subtract_timestamp_timestamp", "subtract_uint64", "timestamp_addMonths_int",
		"timestamp_daysBetween_timestamp", "timestamp_hoursBetween_timestamp", "timestamp_to_day_of_month",
		"timestamp_to_day_of_month_1_based", "timestamp_to_day_of_month_1_based_with_tz",
		"timestamp_to_day_of_month_with_tz", "timestamp_to_day_of_week", "timestamp_to_day_of_week_with_tz",
		"timestamp_to_day_of_year", "timestamp_to_day_of_year_with_tz", "timestamp_to_hours",
		"timestamp_to_hours_with_tz", "timestamp_to_int64", "timestamp_to_milliseconds",
		"timestamp_to_milliseconds_with_tz", "timestamp_to_minutes", "timestamp_to_minutes_with_tz",
		"timestamp_to_month", "timestamp_to_month_with_tz", "timestamp_to_seconds", "timestamp_to_seconds_tz",
		"timestamp_to_year", "timestamp_to_year_with_tz", "timestamp_truncate_duration", "uint64_to_double",
		"uint64_to_int64",
	}
}

// sharedV1 are the overloads of version 1 whose answer is a value that already existed.
func sharedV1() []string {
	return []string{
		"bool_to_bool", "bytes_to_bytes", "cel_block_list", "conditional", "double_to_double",
		"duration_to_duration", "index_list", "index_map", "int64_to_int64", "list_first", "list_last",
		"list_optindex_optional_int", "map_optindex_optional_value", "optional_list_index_int",
		"optional_map_index_value", "optional_none", "optional_of", "optional_ofNonZeroValue",
		"optional_or_optional", "optional_orValue_value", "optional_value", "select_optional_field",
		"string_to_string", "timestamp_to_timestamp", "to_dyn", "type", "uint64_to_uint64",
	}
}

// freshV1 are the overloads of version 1 that make new text, bytes, a list or a map.
func freshV1() []string {
	return []string{
		"add_bytes", "add_string", "base64_decode_string", "base64_decodeUrl_string",
		"base64_encode_bytes", "base64_encodeUrl_bytes", "bool_to_string", "bytes_sha256", "bytes_to_string",
		"double_to_string", "duration_to_string", "dyn_getPath_dyn", "dyn_getPath_dyn_dyn", "int64_to_string",
		"json_encode_dyn", "json_parse_string",

		"list_join", "list_join_string",
		"lists_range",

		"path_base_string", "path_dir_string", "path_ext_string", "path_join_list",
		"regex_extractAll_string_string", "regex_extract_string_string", "regex_replace_string_string_string",
		"regex_replace_string_string_string_int", "semver_parse_string", "shell_quote_string", "string_camelCase",
		"string_char_at_int", "string_format", "string_kebabCase", "string_lower", "string_lower_ascii",
		"string_padEnd_int_string", "string_padStart_int_string", "string_replace_string_string",
		"string_replace_string_string_int", "string_reverse", "string_sha256", "string_snakeCase",
		"string_split_string", "string_split_string_int", "strings_quote", "string_substring_int",
		"string_substring_int_int", "string_to_bytes", "string_trim", "string_trimPrefix_string",
		"string_trimSuffix_string", "string_upper", "string_upper_ascii", "timestamp_formatTime_string",
		"timestamp_to_string", "uint64_to_string", "url_encodePath_string", "url_encode_string",
		"url_parse_string",
	}
}

// grownV1 are the overloads of version 1 that make a list by adding to it as they go.
func grownV1() []string { return []string{"list_flatten", "list_flatten_int"} }

// entriesV1 are the overloads of version 1 that make a list or map of values that already existed.
func entriesV1() []string {
	return []string{
		"@mapInsert_map_key_value",
		"@mapInsert_map_map",
		"add_list",
		"list_bool_sort",
		"list_bool_sortByAssociatedKeys",
		"list_bytes_sort",
		"list_bytes_sortByAssociatedKeys",
		"list_chunk_int",
		"list_distinct",
		"list_double_sort",
		"list_double_sortByAssociatedKeys",
		"list_google.protobuf.Duration_sort",
		"list_google.protobuf.Duration_sortByAssociatedKeys",
		"list_google.protobuf.Timestamp_sort",
		"list_google.protobuf.Timestamp_sortByAssociatedKeys",
		"list_group_keys",
		"list_int_sort",
		"list_int_sortByAssociatedKeys",
		"list_reverse",
		"list_slice",
		"list_string_sort",
		"list_string_sortByAssociatedKeys",
		"list_uint_sort",
		"list_uint_sortByAssociatedKeys",
		"list_zip_list",
		"map_keys",
		"map_merge_map",
		"map_values",
		"optional_unwrap",
		"optional_unwrapOpt",
		"ordered_list",
		"ordered_map",
	}
}

// checkTable refuses an environment that has an overload the table does not name: the table is closed.
func checkTable(env *cel.Env, table map[string]made) error {
	var missing []string
	for name, f := range env.Functions() {
		for _, o := range f.OverloadDecls() {
			if _, ok := table[o.ID()]; !ok {
				missing = append(missing, name+" ("+o.ID()+")")
			}
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return &tableError{Version: LibraryVersion, Missing: missing}
	}
	return nil
}

// tableError says which overloads of an environment the table of its version does not name.
type tableError struct {
	Version int
	Missing []string
}

func (e *tableError) Error() string {
	return fmt.Sprintf("these functions are not on the table of functions of version %d, so they do not run: %v", e.Version, e.Missing)
}
