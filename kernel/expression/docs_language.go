package expression

// The documentation of what the language itself provides, and of the cel-go libraries that are enabled on
// every surface: strings, math, lists, sets, encoders (base64 only), regex, optional values, two-variable
// comprehensions and bindings.
// languageDocs1 documents one group of functions.
func languageDocs1() []FuncDoc {
	return []FuncDoc{
		// size and tests on text
		doc("size", "language", "The number of code points (Unicode characters) in text, bytes in bytes, or entries in a list or map. Positions and lengths in text functions are in code points too.",
			ex("size('héllo')", "5"), ex("[1, 2, 3].size()", "3"), ex("{'a': 1}.size()", "1")),
		doc("contains", "strings", "True when the text holds the other text.", ex("'hello'.contains('ell')", "true")),
		doc("startsWith", "strings", "True when the text begins with the other text.", ex("'release/1.2'.startsWith('release/')", "true")),
		doc("endsWith", "strings", "True when the text ends with the other text.", ex("'a.tar.gz'.endsWith('.gz')", "true")),
		doc("matches", "strings", "True when the text matches a regular expression (RE2). The pattern must be written out between quotes.",
			ex("'release/1.2'.matches('^release/[0-9.]+$')", "true"), ex("matches('abc', 'b')", "true")),
		doc("has", "language", "True when a field or key is present. Use it before reading what may be missing.",
			ex("has({'a': 1}.a)", "true"), ex("has({'a': 1}.b)", "false")).sig("has(x.field)"),
		doc("type", "language", "The type of a value, to compare with int, string, bool, double, list, map and so on.",
			ex("type(1) == int", "true"), ex("type('a') == string", "true")),
		doc("dyn", "language", "Marks a value as of unknown type, so the checker does not object to how it is used.", ex("dyn(1) == 1", "true")),
		// conversions
		doc("int", "conversion", "Whole number from text, a decimal (cut towards zero), an unsigned number, a duration (in nanoseconds) or a timestamp (seconds since 1970). Text that is not a number is an error.",
			ex("int('42')", "42"), ex("int(3.9)", "3"), ex("int(duration('2s'))", "2000000000"), bad("int('x')", "conversion")),
		doc("uint", "conversion", "Unsigned whole number from text, a number or a decimal. A negative number is an error.",
			ex("uint('7')", "7u"), bad("uint(-1)", "overflow")),
		doc("double", "conversion", "Decimal number from text or a whole number. Text that is not a number is an error.",
			ex("double('1.5')", "1.5"), ex("double(2)", "2.0"), bad("double('x')", "conversion")),
		doc("string", "conversion", "Text from a number, true or false, bytes, a timestamp or a duration. A decimal number is written in the fewest digits that read back as the same number, and never with an exponent, the same as in a ${{ }} segment of a template. A number that is not finite is an error.",
			ex("string(12)", "'12'"), ex("string(true)", "'true'"), ex("string(1.5)", "'1.5'"), ex("string(100000000.0)", "'100000000'"), ex("string(0.000001)", "'0.000001'"), ex("string(2.0)", "'2'"),
			ex("string(duration('90s'))", "'90s'"), bad("string(1.0 / 0.0)", "not a finite number")),
		doc("bytes", "conversion", "Bytes from text.", ex("bytes('abc').size()", "3")),
		doc("bool", "conversion", "True or false from the text \"true\" or \"false\" (any other text is an error).",
			ex("bool('true')", "true"), bad("bool('yes')", "conversion")),
		doc("duration", "time", "A length of time from text such as \"90s\", \"1h30m\" or \"250ms\". Anything else is an error.",
			ex("duration('1h30m') == duration('5400s')", "true"), bad("duration('soon')", "not a length of time")),
		doc("timestamp", "time", "A moment from RFC 3339 text such as \"2024-03-01T10:00:00Z\", or from seconds since 1970. Any other text is an error.",
			ex("timestamp('2024-03-01T10:00:00Z').getFullYear()", "2024"), ex("timestamp(0) == timestamp('1970-01-01T00:00:00Z')", "true"),
			bad("timestamp('2024-03-01')", "not a time")),
	}
}

// languageDocs2 documents one group of functions.
func languageDocs2() []FuncDoc {
	return []FuncDoc{
		// time getters
		doc("getFullYear", "time", "The year of a timestamp (UTC, or in the time zone named in the argument).", ex("timestamp('2024-03-01T10:20:30Z').getFullYear()", "2024")),
		doc("getMonth", "time", "The month of a timestamp, counted from 0 (January is 0).", ex("timestamp('2024-03-01T10:20:30Z').getMonth()", "2")),
		doc("getDate", "time", "The day of the month of a timestamp, counted from 1.", ex("timestamp('2024-03-01T10:20:30Z').getDate()", "1")),
		doc("getDayOfMonth", "time", "The day of the month of a timestamp, counted from 0.", ex("timestamp('2024-03-01T10:20:30Z').getDayOfMonth()", "0")),
		doc("getDayOfWeek", "time", "The day of the week of a timestamp, Sunday is 0.", ex("timestamp('2024-03-01T10:20:30Z').getDayOfWeek()", "5")),
		doc("getDayOfYear", "time", "The day of the year of a timestamp, counted from 0.", ex("timestamp('2024-03-01T10:20:30Z').getDayOfYear()", "60")),
		doc("getHours", "time", "The hour of a timestamp (0 to 23), or the whole hours of a duration.",
			ex("timestamp('2024-03-01T10:20:30Z').getHours()", "10"), ex("duration('150m').getHours()", "2")),
		doc("getMinutes", "time", "The minute of a timestamp (0 to 59), or the whole minutes of a duration.",
			ex("timestamp('2024-03-01T10:20:30Z').getMinutes()", "20"), ex("duration('150m').getMinutes()", "150")),
		doc("getSeconds", "time", "The second of a timestamp (0 to 59), or the whole seconds of a duration.",
			ex("timestamp('2024-03-01T10:20:30Z').getSeconds()", "30"), ex("duration('2m').getSeconds()", "120")),
		doc("getMilliseconds", "time", "The milliseconds part of a timestamp, or the whole milliseconds of a duration.",
			ex("timestamp('2024-03-01T10:20:30.250Z').getMilliseconds()", "250"), ex("duration('1500ms').getMilliseconds()", "1500")),
	}
}

// languageDocs3 documents one group of functions.
func languageDocs3() []FuncDoc {
	return []FuncDoc{
		// strings library
		doc("charAt", "strings", "The character at a position, counted from 0. Out of range is an error.", ex("'hello'.charAt(1)", "'e'"), bad("'hello'.charAt(9)", "index")),
		doc("indexOf", "strings", "The position of the first occurrence, or -1.", ex("'hello'.indexOf('l')", "2"), ex("'hello'.indexOf('z')", "-1")),
		doc("lastIndexOf", "strings", "The position of the last occurrence, or -1.", ex("'hello'.lastIndexOf('l')", "3")),
		doc("replace", "strings", "Replaces every occurrence of a text, or only the first n when a count is given.",
			ex("'a-b-c'.replace('-', '+')", "'a+b+c'"), ex("'a-b-c'.replace('-', '+', 1)", "'a+b-c'")),
		doc("split", "strings", "Splits text at a separator, into at most n parts when a limit is given.",
			ex("'a,b,c'.split(',')", "['a', 'b', 'c']"), ex("'a,b,c'.split(',', 2)", "['a', 'b,c']")),
		doc("substring", "strings", "The text from a start position, up to an end position when given. Positions count from 0.",
			ex("'hello'.substring(1, 3)", "'el'"), ex("'hello'.substring(3)", "'lo'"), bad("'hello'.substring(9)", "index")),
		doc("trim", "strings", "Removes white space from both ends.", ex("'  hi  '.trim()", "'hi'")),
		doc("join", "strings", "Joins a list of text with a separator (none by default).", ex("['a', 'b'].join('-')", "'a-b'"), ex("['a', 'b'].join()", "'ab'")),
		doc("reverse", "strings", "Text or a list in the opposite order.", ex("'abc'.reverse()", "'cba'"), ex("[1, 2, 3].reverse()", "[3, 2, 1]")),
		doc("format", "strings", "Fills %s, %d, %f, %x, %o, %b, %e and %% in the text from a list of values.",
			ex("'%s is %d'.format(['x', 3])", "'x is 3'"), ex("'%.2f'.format([1.0])", "'1.00'")),
		doc("strings.quote", "strings", "The text in double quotes, with special characters escaped.", ex("strings.quote('hi')", "'\"hi\"'")),
	}
}

// languageDocs4 documents one group of functions.
func languageDocs4() []FuncDoc {
	return []FuncDoc{
		// lists library
		doc("distinct", "lists", "The list without repeated values, in order of first appearance.", ex("[1, 2, 1, 3, 2].distinct()", "[1, 2, 3]")),
		doc("flatten", "lists", "One level of nesting removed, or the given number of levels.", ex("[[1], [2, 3]].flatten()", "[1, 2, 3]")),
		doc("slice", "lists", "The items from a start position up to an end position (not included).", ex("[1, 2, 3, 4].slice(1, 3)", "[2, 3]")),
		doc("sort", "lists", "A list of numbers, text, true/false, times or durations in ascending order.", ex("[3, 1, 2].sort()", "[1, 2, 3]"), ex("['b', 'a'].sort()", "['a', 'b']")),
		doc("lists.range", "lists", "The whole numbers from 0 up to n (not included).", ex("lists.range(3)", "[0, 1, 2]")),
		doc("hasAll", "lists", "True when the list holds every value of the other list.", ex("[1, 2, 3].hasAll([1, 2])", "true")),
		doc("hasAny", "lists", "True when the list holds at least one value of the other list.", ex("[1, 2, 3].hasAny([3, 9])", "true")),
		doc("hasOnly", "lists", "True when every value of the list is in the other list.", ex("[1, 1].hasOnly([1, 2])", "true")),
		doc("hasExactly", "lists", "True when the two lists hold the same values, whatever the order and repeats.", ex("[1, 2].hasExactly([2, 1])", "true")),
		doc("first", "lists", "The first item as an optional value (empty for an empty list).", ex("[7, 8].first().value()", "7"), ex("[].first().hasValue()", "false")),
		doc("last", "lists", "The last item as an optional value (empty for an empty list).", ex("[7, 8].last().value()", "8")),
		doc("sortBy", "lists", "Sorts a list by a key worked out for each item. The sort is stable: items with equal keys stay in the order they had.", ex("['bb', 'a', 'ccc'].sortBy(s, s.size())", "['a', 'bb', 'ccc']"), ex("['bb', 'cc', 'a', 'dd'].sortBy(s, s.size())", "['a', 'bb', 'cc', 'dd']")).sig("list.sortBy(item, key)"),
		// sets
		doc("sets.contains", "sets", "True when the first list holds every value of the second.", ex("sets.contains([1, 2, 3], [1, 2])", "true")),
		doc("sets.equivalent", "sets", "True when both lists hold the same values, whatever the order and repeats.", ex("sets.equivalent([1, 2, 2], [2, 1])", "true")),
		doc("sets.intersects", "sets", "True when the lists share at least one value.", ex("sets.intersects([1, 2], [2, 3])", "true")),
	}
}

// languageDocs5 documents one group of functions.
func languageDocs5() []FuncDoc {
	return []FuncDoc{
		// math library
		doc("math.abs", "math", "The size of a number without its sign.", ex("math.abs(-3)", "3"), ex("math.abs(-1.5)", "1.5")),
		doc("math.ceil", "math", "The next whole number up.", ex("math.ceil(1.2)", "2.0")),
		doc("math.floor", "math", "The next whole number down.", ex("math.floor(1.8)", "1.0")),
		doc("math.round", "math", "The nearest whole number; halves round away from zero.", ex("math.round(1.5)", "2.0"), ex("math.round(-1.5)", "-2.0")),
		doc("math.trunc", "math", "The decimal with its fraction cut off.", ex("math.trunc(-1.7)", "-1.0")),
		doc("math.sign", "math", "-1, 0 or 1 by the sign of a number.", ex("math.sign(-5)", "-1"), ex("math.sign(0)", "0")),
		doc("math.sqrt", "math", "The square root, as a decimal. The root of a negative number is NaN.", ex("math.sqrt(16)", "4.0")),
		doc("math.isFinite", "math", "True when the decimal is neither infinite nor NaN.", ex("math.isFinite(1.0)", "true")),
		doc("math.isInf", "math", "True when the decimal is infinite.", ex("math.isInf(1.0 / 0.0)", "true")),
		doc("math.isNaN", "math", "True when the decimal is not a number.", ex("math.isNaN(0.0 / 0.0)", "true")),
		doc("math.greatest", "math", "The largest of the numbers given, or of a list of numbers. An empty list is an error.",
			ex("math.greatest(1, 5, 3)", "5"), ex("math.greatest([4, 9, 2])", "9")).sig("math.greatest(a, b, ...) or math.greatest(list)"),
		doc("math.least", "math", "The smallest of the numbers given, or of a list of numbers. An empty list is an error.",
			ex("math.least(4, 2, 8)", "2"), ex("math.least([4, 9, 2])", "2")).sig("math.least(a, b, ...) or math.least(list)"),
		doc("math.bitAnd", "math", "Bitwise and of two whole numbers.", ex("math.bitAnd(6, 3)", "2")),
		doc("math.bitOr", "math", "Bitwise or of two whole numbers.", ex("math.bitOr(4, 1)", "5")),
		doc("math.bitXor", "math", "Bitwise exclusive or of two whole numbers.", ex("math.bitXor(5, 1)", "4")),
		doc("math.bitNot", "math", "Bitwise not of a whole number.", ex("math.bitNot(0)", "-1")),
		doc("math.bitShiftLeft", "math", "Moves the bits of a whole number left.", ex("math.bitShiftLeft(1, 3)", "8")),
		doc("math.bitShiftRight", "math", "Moves the bits of a whole number right.", ex("math.bitShiftRight(8, 2)", "2")),
		// regex
		doc("regex.replace", "strings", "Replaces matches of a regular expression; \\1 in the replacement is the first group. The pattern must be written out.",
			ex("regex.replace('a1b22', '[0-9]+', '#')", "'a#b#'"), ex("regex.replace('2024-03', '([0-9]+)-([0-9]+)', '\\\\2/\\\\1')", "'03/2024'")),
		doc("regex.extract", "strings", "The first match as an optional value (empty when nothing matches); with one group, that group.",
			ex("regex.extract('v1.2', '[0-9]+').value()", "'1'"), ex("regex.extract('abc', '[0-9]+').hasValue()", "false")),
		doc("regex.extractAll", "strings", "Every match, in order.", ex("regex.extractAll('a1b22', '[0-9]+')", "['1', '22']")),
		// encoders
		doc("base64.encode", "encoding", "Bytes as base64 text.", ex("base64.encode(b'hi')", "'aGk='")),
		doc("base64.decode", "encoding", "Bytes from base64 text. Text that is not base64 is an error.", ex("base64.decode('aGk=') == b'hi'", "true"), bad("base64.decode('!!')", "illegal")),
	}
}

// languageDocs6 documents one group of functions.
func languageDocs6() []FuncDoc {
	return []FuncDoc{
		// optional
		doc("optional.of", "optional", "An optional value that holds the value.", ex("optional.of(1).value()", "1")),
		doc("optional.none", "optional", "An optional value that holds nothing.", ex("optional.none().hasValue()", "false")),
		doc("optional.ofNonZeroValue", "optional", "Holds the value unless it is empty, zero or false.", ex("optional.ofNonZeroValue('').hasValue()", "false"), ex("optional.ofNonZeroValue('a').value()", "'a'")),
		doc("optional.unwrap", "optional", "The values held in a list of optional values, leaving out the empty ones.", ex("optional.unwrap([optional.of(1), optional.none()])", "[1]")),
		doc("unwrapOpt", "optional", "The same as optional.unwrap, written on the list.", ex("[optional.of(1), optional.none()].unwrapOpt()", "[1]")),
		doc("hasValue", "optional", "True when the optional value holds something.", ex("optional.of(1).hasValue()", "true")),
		doc("value", "optional", "What the optional value holds. An empty optional value is an error.", ex("optional.of(1).value()", "1"), bad("optional.none().value()", "optional")),
		doc("or", "optional", "This optional value if it holds something, otherwise the other one.", ex("optional.none().or(optional.of(2)).value()", "2")),
		doc("orValue", "optional", "What the optional value holds, or the default when it holds nothing.", ex("optional.none().orValue(5)", "5"), ex("{'a': 1}.?b.orValue(0)", "0")),
		doc("optMap", "optional", "Applies a calculation to what an optional value holds; an empty one stays empty.", ex("optional.of(2).optMap(x, x * 10).value()", "20")).sig("optional.optMap(x, calculation)"),
		doc("optFlatMap", "optional", "Like optMap, for a calculation that itself gives an optional value.", ex("optional.of({'a': 1}).optFlatMap(m, m.?a).value()", "1")).sig("optional.optFlatMap(x, calculation)"),
		// loops and bindings
		doc("all", "loops", "True when the condition holds for every item of a list (or key of a map). With two names: index and item, or key and value.",
			ex("[1, 2, 3].all(n, n > 0)", "true"), ex("{'a': 1}.all(k, v, v > 0)", "true")).sig("list.all(item, condition)  map.all(key, condition)  all(i, v, condition)"),
		doc("exists", "loops", "True when the condition holds for at least one item.", ex("[1, 2, 3].exists(n, n > 2)", "true"), ex("[5, 6].exists(i, v, i == 1 && v == 6)", "true")).sig("list.exists(item, condition)"),
		doc("exists_one", "loops", "True when the condition holds for exactly one item.", ex("[1, 2, 3].exists_one(n, n > 2)", "true")).sig("list.exists_one(item, condition)"),
		doc("existsOne", "loops", "The same as exists_one, written with two names (index and item, or key and value).", ex("[1, 2, 3].existsOne(i, v, v > 2)", "true")).sig("x.existsOne(i, v, condition)"),
		doc("filter", "loops", "The items for which the condition holds.", ex("[1, 2, 3, 4].filter(n, n % 2 == 0)", "[2, 4]")).sig("list.filter(item, condition)"),
		doc("map", "loops", "A list of what a calculation gives for each item; a second form keeps only the items that pass a condition.",
			ex("[1, 2, 3].map(n, n * n)", "[1, 4, 9]"), ex("[1, 2, 3, 4].map(n, n % 2 == 0, n * 10)", "[20, 40]")).sig("list.map(item, calculation)  list.map(item, condition, calculation)"),
		doc("transformList", "loops", "Like map, with two names (index and item, or key and value), and an optional condition before the calculation.",
			ex("['a', 'b'].transformList(i, v, v + string(i))", "['a0', 'b1']"), ex("{'a': 1, 'b': 2}.transformList(k, v, v > 1, k)", "['b']")).sig("x.transformList(i, v, calculation)"),
		doc("transformMap", "loops", "A map with the same keys and a calculated value for each.", ex("{'a': 1, 'b': 2}.transformMap(k, v, v * 10)", "{'a': 10, 'b': 20}")).sig("x.transformMap(k, v, calculation)"),
		doc("transformMapEntry", "loops", "A map built from one single-entry map per item, for changing keys as well as values.",
			ex("{'a': 1}.transformMapEntry(k, v, {k + '!': v + 1})", "{'a!': 2}")).sig("x.transformMapEntry(k, v, {newKey: newValue})"),
		doc("cel.bind", "loops", "Names a calculated value so it can be used more than once.", ex("cel.bind(n, 3 * 4, n + n)", "24")).sig("cel.bind(name, value, expression)"),
	}
}
