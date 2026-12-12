# The expression language

<Status s="review" />

This is the reference for the expression language (CEL) as written in the expression package. The package is in review and is not on the main branch yet. Read [the expression language](../learn/the-expression-language.md) first for the ideas.

**This page is generated.** The function table below is copied from the package's own documentation, which a test of the package keeps equal to the code, so it cannot drift. Do not edit it here: change the package, then run `npm run reference`.

### Language basics

#### `dyn`

`dyn(A) -> dyn`

Marks a value as of unknown type, so the checker does not object to how it is used.

```cel
dyn(1) == 1 => true
```

#### `has`

`has(x.field)`

True when a field or key is present. Use it before reading what may be missing.

```cel
has({'a': 1}.a) => true
has({'a': 1}.b) => false
```

#### `size`

`bytes.size() -> int`

`list(A).size() -> int`

`map(A, B).size() -> int`

`size(bytes) -> int`

`size(list(A)) -> int`

`size(map(A, B)) -> int`

`size(string) -> int`

`string.size() -> int`

The number of code points (Unicode characters) in text, bytes in bytes, or entries in a list or map. Positions and lengths in text functions are in code points too.

```cel
size('héllo') => 5
[1, 2, 3].size() => 3
{'a': 1}.size() => 1
```

#### `type`

`type(A) -> type(A)`

The type of a value, to compare with int, string, bool, double, list, map and so on.

```cel
type(1) == int => true
type('a') == string => true
```

### Conversions

#### `bool`

`bool(bool) -> bool`

`bool(string) -> bool`

True or false from the text "true" or "false" (any other text is an error).

```cel
bool('true') => true
bool('yes') => error: conversion
```

#### `bytes`

`bytes(bytes) -> bytes`

`bytes(string) -> bytes`

Bytes from text.

```cel
bytes('abc').size() => 3
```

#### `double`

`double(double) -> double`

`double(int) -> double`

`double(string) -> double`

`double(uint) -> double`

Decimal number from text or a whole number. Text that is not a number is an error.

```cel
double('1.5') => 1.5
double(2) => 2.0
double('x') => error: conversion
```

#### `int`

`int(double) -> int`

`int(duration) -> int`

`int(int) -> int`

`int(string) -> int`

`int(timestamp) -> int`

`int(uint) -> int`

Whole number from text, a decimal (cut towards zero), an unsigned number, a duration (in nanoseconds) or a timestamp (seconds since 1970). Text that is not a number is an error.

```cel
int('42') => 42
int(3.9) => 3
int(duration('2s')) => 2000000000
int('x') => error: conversion
```

#### `string`

`string(bool) -> string`

`string(bytes) -> string`

`string(double) -> string`

`string(duration) -> string`

`string(int) -> string`

`string(string) -> string`

`string(timestamp) -> string`

`string(uint) -> string`

Text from a number, true or false, bytes, a timestamp or a duration. A decimal number is written in the fewest digits that read back as the same number, and never with an exponent, the same as in a `${{ }}` segment of a template. A number that is not finite is an error.

```cel
string(12) => '12'
string(true) => 'true'
string(1.5) => '1.5'
string(100000000.0) => '100000000'
string(0.000001) => '0.000001'
string(2.0) => '2'
string(duration('90s')) => '90s'
string(1.0 / 0.0) => error: not a finite number
```

#### `uint`

`uint(double) -> uint`

`uint(int) -> uint`

`uint(string) -> uint`

`uint(uint) -> uint`

Unsigned whole number from text, a number or a decimal. A negative number is an error.

```cel
uint('7') => 7u
uint(-1) => error: overflow
```

### Text

#### `camelCase`

`string.camelCase() -> string`

Words joined with each one after the first starting in upper case.

```cel
'foo-bar baz'.camelCase() => 'fooBarBaz'
```

#### `charAt`

`string.charAt(int) -> string`

The character at a position, counted from 0. Out of range is an error.

```cel
'hello'.charAt(1) => 'e'
'hello'.charAt(9) => error: index
```

#### `contains`

`string.contains(string) -> bool`

True when the text holds the other text.

```cel
'hello'.contains('ell') => true
```

#### `endsWith`

`string.endsWith(string) -> bool`

True when the text ends with the other text.

```cel
'a.tar.gz'.endsWith('.gz') => true
```

#### `format`

`string.format(list(dyn)) -> string`

Fills %s, %d, %f, %x, %o, %b, %e and %% in the text from a list of values.

```cel
'%s is %d'.format(['x', 3]) => 'x is 3'
'%.2f'.format([1.0]) => '1.00'
```

#### `indexOf`

`string.indexOf(string) -> int`

`string.indexOf(string, int) -> int`

The position of the first occurrence, or -1.

```cel
'hello'.indexOf('l') => 2
'hello'.indexOf('z') => -1
```

#### `join`

`list(string).join() -> string`

`list(string).join(string) -> string`

Joins a list of text with a separator (none by default).

```cel
['a', 'b'].join('-') => 'a-b'
['a', 'b'].join() => 'ab'
```

#### `kebabCase`

`string.kebabCase() -> string`

Words in lower case joined with dashes; useful for names and image tags.

```cel
'Release Candidate_2'.kebabCase() => 'release-candidate-2'
'HTTPServerName'.kebabCase() => 'http-server-name'
```

#### `lastIndexOf`

`string.lastIndexOf(string) -> int`

`string.lastIndexOf(string, int) -> int`

The position of the last occurrence, or -1.

```cel
'hello'.lastIndexOf('l') => 3
```

#### `lower`

`string.lower() -> string`

All letters in lower case, for every alphabet, the same on every machine (not just A-Z).

```cel
'Hello Ärger'.lower() => 'hello ärger'
```

#### `matches`

`matches(string, string) -> bool`

`string.matches(string) -> bool`

True when the text matches a regular expression (RE2). The pattern must be written out between quotes.

```cel
'release/1.2'.matches('^release/[0-9.]+$') => true
matches('abc', 'b') => true
```

#### `padEnd`

`string.padEnd(int, string) -> string`

Pads the end with a character (or text) until the text is the given length.

```cel
'ab'.padEnd(5, '.') => 'ab...'
```

#### `padStart`

`string.padStart(int, string) -> string`

Pads the beginning with a character (or text) until the text is the given length. Longer text is left as it is.

```cel
'7'.padStart(3, '0') => '007'
'abcd'.padStart(2, '0') => 'abcd'
'7'.padStart(3, '') => error: padding
```

#### `regex.extract`

`regex.extract(string, string) -> optional(string)`

The first match as an optional value (empty when nothing matches); with one group, that group.

```cel
regex.extract('v1.2', '[0-9]+').value() => '1'
regex.extract('abc', '[0-9]+').hasValue() => false
```

#### `regex.extractAll`

`regex.extractAll(string, string) -> list(string)`

Every match, in order.

```cel
regex.extractAll('a1b22', '[0-9]+') => ['1', '22']
```

#### `regex.replace`

`regex.replace(string, string, string) -> string`

`regex.replace(string, string, string, int) -> string`

Replaces matches of a regular expression; \1 in the replacement is the first group. The pattern must be written out.

```cel
regex.replace('a1b22', '[0-9]+', '#') => 'a#b#'
regex.replace('2024-03', '([0-9]+)-([0-9]+)', '\\2/\\1') => '03/2024'
```

#### `replace`

`string.replace(string, string) -> string`

`string.replace(string, string, int) -> string`

Replaces every occurrence of a text, or only the first n when a count is given.

```cel
'a-b-c'.replace('-', '+') => 'a+b+c'
'a-b-c'.replace('-', '+', 1) => 'a+b-c'
```

#### `reverse`

`list(T).reverse() -> list(T)`

`string.reverse() -> string`

Text or a list in the opposite order.

```cel
'abc'.reverse() => 'cba'
[1, 2, 3].reverse() => [3, 2, 1]
```

#### `snakeCase`

`string.snakeCase() -> string`

Words in lower case joined with underscores.

```cel
'fooBar baz'.snakeCase() => 'foo_bar_baz'
```

#### `split`

`string.split(string) -> list(string)`

`string.split(string, int) -> list(string)`

Splits text at a separator, into at most n parts when a limit is given.

```cel
'a,b,c'.split(',') => ['a', 'b', 'c']
'a,b,c'.split(',', 2) => ['a', 'b,c']
```

#### `startsWith`

`string.startsWith(string) -> bool`

True when the text begins with the other text.

```cel
'release/1.2'.startsWith('release/') => true
```

#### `strings.quote`

`strings.quote(string) -> string`

The text in double quotes, with special characters escaped.

```cel
strings.quote('hi') => '"hi"'
```

#### `substring`

`string.substring(int) -> string`

`string.substring(int, int) -> string`

The text from a start position, up to an end position when given. Positions count from 0.

```cel
'hello'.substring(1, 3) => 'el'
'hello'.substring(3) => 'lo'
'hello'.substring(9) => error: index
```

#### `trim`

`string.trim() -> string`

Removes white space from both ends.

```cel
'  hi  '.trim() => 'hi'
```

#### `trimPrefix`

`string.trimPrefix(string) -> string`

The text without the given beginning, if it has it.

```cel
'release/1.2'.trimPrefix('release/') => '1.2'
'abc'.trimPrefix('x') => 'abc'
```

#### `trimSuffix`

`string.trimSuffix(string) -> string`

The text without the given ending, if it has it.

```cel
'a.tar.gz'.trimSuffix('.gz') => 'a.tar'
```

#### `upper`

`string.upper() -> string`

All letters in upper case, for every alphabet, the same on every machine.

```cel
'Hello ärger'.upper() => 'HELLO ÄRGER'
```

### Lists

#### `chunk`

`list(T).chunk(int) -> list(list(T))`

Splits a list into lists of at most n items.

```cel
[1, 2, 3, 4, 5].chunk(2) => [[1, 2], [3, 4], [5]]
[1].chunk(0) => error: at least 1
```

#### `distinct`

`list(T).distinct() -> list(T)`

The list without repeated values, in order of first appearance.

```cel
[1, 2, 1, 3, 2].distinct() => [1, 2, 3]
```

#### `first`

`list(V).first() -> optional(V)`

The first item as an optional value (empty for an empty list).

```cel
[7, 8].first().value() => 7
[].first().hasValue() => false
```

#### `flatten`

`list(dyn).flatten(int) -> list(dyn)`

`list(list(T)).flatten() -> list(T)`

One level of nesting removed, or the given number of levels.

```cel
[[1], [2, 3]].flatten() => [1, 2, 3]
```

#### `groupBy`

`list.groupBy(item, key)`

A map from each key (which must be text) to the list of items that have it, in their original order.

```cel
['apple', 'avocado', 'banana'].groupBy(s, s.substring(0, 1)) => {'a': ['apple', 'avocado'], 'b': ['banana']}
[1, 2].groupBy(n, n) => error: must be text
```

#### `hasAll`

`list(T).hasAll(list(T)) -> bool`

True when the list holds every value of the other list.

```cel
[1, 2, 3].hasAll([1, 2]) => true
```

#### `hasAny`

`list(T).hasAny(list(T)) -> bool`

True when the list holds at least one value of the other list.

```cel
[1, 2, 3].hasAny([3, 9]) => true
```

#### `hasExactly`

`list(T).hasExactly(list(T)) -> bool`

True when the two lists hold the same values, whatever the order and repeats.

```cel
[1, 2].hasExactly([2, 1]) => true
```

#### `hasOnly`

`list(T).hasOnly(list(T)) -> bool`

True when every value of the list is in the other list.

```cel
[1, 1].hasOnly([1, 2]) => true
```

#### `last`

`list(V).last() -> optional(V)`

The last item as an optional value (empty for an empty list).

```cel
[7, 8].last().value() => 8
```

#### `lists.range`

`lists.range(int) -> list(int)`

The whole numbers from 0 up to n (not included).

```cel
lists.range(3) => [0, 1, 2]
```

#### `mean`

`list(double).mean() -> double`

`list(int).mean() -> double`

`list(uint).mean() -> double`

The average of a list of numbers, as a decimal number. An empty list is an error (there is no average of nothing), and so is a list with a number that is not finite.

```cel
[1, 2, 6].mean() => 3.0
[0.5, 1.5].mean() => 1.0
[].mean() => error: empty list
```

#### `median`

`list(double).median() -> double`

`list(int).median() -> double`

`list(uint).median() -> double`

The middle value of a list of numbers, as a decimal number: the middle one of the sorted values, or the average of the two middle ones when there is an even number of them. An empty list is an error.

```cel
[5, 1, 3].median() => 3.0
[1, 2, 3, 10].median() => 2.5
[].median() => error: empty list
```

#### `slice`

`list(T).slice(int, int) -> list(T)`

The items from a start position up to an end position (not included).

```cel
[1, 2, 3, 4].slice(1, 3) => [2, 3]
```

#### `sort`

`list(bool).sort() -> list(bool)`

`list(bytes).sort() -> list(bytes)`

`list(double).sort() -> list(double)`

`list(duration).sort() -> list(duration)`

`list(int).sort() -> list(int)`

`list(string).sort() -> list(string)`

`list(timestamp).sort() -> list(timestamp)`

`list(uint).sort() -> list(uint)`

A list of numbers, text, true/false, times or durations in ascending order.

```cel
[3, 1, 2].sort() => [1, 2, 3]
['b', 'a'].sort() => ['a', 'b']
```

#### `sortBy`

`list.sortBy(item, key)`

Sorts a list by a key worked out for each item. The sort is stable: items with equal keys stay in the order they had.

```cel
['bb', 'a', 'ccc'].sortBy(s, s.size()) => ['a', 'bb', 'ccc']
['bb', 'cc', 'a', 'dd'].sortBy(s, s.size()) => ['a', 'bb', 'cc', 'dd']
```

#### `sum`

`list(double).sum() -> double`

`list(int).sum() -> int`

`list(uint).sum() -> uint`

The total of a list of numbers; an empty list gives 0. A whole-number total that does not fit is an error, not a wrong number.

```cel
[1, 2, 3].sum() => 6
[1.5, 2.5].sum() => 4.0
[].sum() == 0 => true
[9223372036854775807, 1].sum() => error: overflow
```

#### `zip`

`list(T).zip(list(U)) -> list(list(dyn))`

Pairs the items of two lists of the same length.

```cel
[1, 2].zip(['a', 'b']) => [[1, 'a'], [2, 'b']]
[1].zip([1, 2]) => error: same length
```

### Maps

#### `keys`

`map(K, V).keys() -> list(K)`

The keys of a map, in sorted order.

```cel
{'b': 1, 'a': 2}.keys() => ['a', 'b']
```

#### `merge`

`map(K, V).merge(map(K, V)) -> map(K, V)`

A map with the entries of both; where both have a key, the second one wins.

```cel
{'a': 1, 'b': 2}.merge({'b': 3}) => {'a': 1, 'b': 3}
```

#### `values`

`map(K, V).values() -> list(V)`

The values of a map, in the sorted order of their keys.

```cel
{'b': 1, 'a': 2}.values() => [2, 1]
```

### Numbers

#### `math.abs`

`math.abs(double) -> double`

`math.abs(int) -> int`

`math.abs(uint) -> uint`

The size of a number without its sign.

```cel
math.abs(-3) => 3
math.abs(-1.5) => 1.5
```

#### `math.bitAnd`

`math.bitAnd(int, int) -> int`

`math.bitAnd(uint, uint) -> uint`

Bitwise and of two whole numbers.

```cel
math.bitAnd(6, 3) => 2
```

#### `math.bitNot`

`math.bitNot(int) -> int`

`math.bitNot(uint) -> uint`

Bitwise not of a whole number.

```cel
math.bitNot(0) => -1
```

#### `math.bitOr`

`math.bitOr(int, int) -> int`

`math.bitOr(uint, uint) -> uint`

Bitwise or of two whole numbers.

```cel
math.bitOr(4, 1) => 5
```

#### `math.bitShiftLeft`

`math.bitShiftLeft(int, int) -> int`

`math.bitShiftLeft(uint, int) -> uint`

Moves the bits of a whole number left.

```cel
math.bitShiftLeft(1, 3) => 8
```

#### `math.bitShiftRight`

`math.bitShiftRight(int, int) -> int`

`math.bitShiftRight(uint, int) -> uint`

Moves the bits of a whole number right.

```cel
math.bitShiftRight(8, 2) => 2
```

#### `math.bitXor`

`math.bitXor(int, int) -> int`

`math.bitXor(uint, uint) -> uint`

Bitwise exclusive or of two whole numbers.

```cel
math.bitXor(5, 1) => 4
```

#### `math.ceil`

`math.ceil(double) -> double`

The next whole number up.

```cel
math.ceil(1.2) => 2.0
```

#### `math.floor`

`math.floor(double) -> double`

The next whole number down.

```cel
math.floor(1.8) => 1.0
```

#### `math.greatest`

`math.greatest(a, b, ...) or math.greatest(list)`

The largest of the numbers given, or of a list of numbers. An empty list is an error.

```cel
math.greatest(1, 5, 3) => 5
math.greatest([4, 9, 2]) => 9
```

#### `math.isFinite`

`math.isFinite(double) -> bool`

True when the decimal is neither infinite nor NaN.

```cel
math.isFinite(1.0) => true
```

#### `math.isInf`

`math.isInf(double) -> bool`

True when the decimal is infinite.

```cel
math.isInf(1.0 / 0.0) => true
```

#### `math.isNaN`

`math.isNaN(double) -> bool`

True when the decimal is not a number.

```cel
math.isNaN(0.0 / 0.0) => true
```

#### `math.least`

`math.least(a, b, ...) or math.least(list)`

The smallest of the numbers given, or of a list of numbers. An empty list is an error.

```cel
math.least(4, 2, 8) => 2
math.least([4, 9, 2]) => 2
```

#### `math.round`

`math.round(double) -> double`

The nearest whole number; halves round away from zero.

```cel
math.round(1.5) => 2.0
math.round(-1.5) => -2.0
```

#### `math.sign`

`math.sign(double) -> double`

`math.sign(int) -> int`

`math.sign(uint) -> uint`

-1, 0 or 1 by the sign of a number.

```cel
math.sign(-5) => -1
math.sign(0) => 0
```

#### `math.sqrt`

`math.sqrt(double) -> double`

`math.sqrt(int) -> double`

`math.sqrt(uint) -> double`

The square root, as a decimal. The root of a negative number is NaN.

```cel
math.sqrt(16) => 4.0
```

#### `math.trunc`

`math.trunc(double) -> double`

The decimal with its fraction cut off.

```cel
math.trunc(-1.7) => -1.0
```

### Sets

#### `sets.contains`

`sets.contains(list(T), list(T)) -> bool`

True when the first list holds every value of the second.

```cel
sets.contains([1, 2, 3], [1, 2]) => true
```

#### `sets.equivalent`

`sets.equivalent(list(T), list(T)) -> bool`

True when both lists hold the same values, whatever the order and repeats.

```cel
sets.equivalent([1, 2, 2], [2, 1]) => true
```

#### `sets.intersects`

`sets.intersects(list(T), list(T)) -> bool`

True when the lists share at least one value.

```cel
sets.intersects([1, 2], [2, 3]) => true
```

### Base64

#### `base64.decode`

`base64.decode(string) -> bytes`

Bytes from base64 text. Text that is not base64 is an error.

```cel
base64.decode('aGk=') == b'hi' => true
base64.decode('!!') => error: illegal
```

#### `base64.decodeUrl`

`base64.decodeUrl(string) -> bytes`

Bytes from URL-safe base64 text, with or without padding. Anything else is an error.

```cel
base64.decodeUrl('__4') == b'\xff\xfe' => true
base64.decodeUrl('a b') => error: base64.decodeUrl
```

#### `base64.encode`

`base64.encode(bytes) -> string`

Bytes as base64 text.

```cel
base64.encode(b'hi') => 'aGk='
```

#### `base64.encodeUrl`

`base64.encodeUrl(bytes) -> string`

Bytes as URL-safe base64 text (- and _ instead of + and /), without the = padding.

```cel
base64.encodeUrl(b'\xff\xfe') => '__4'
```

### JSON and paths

#### `getPath`

`value.getPath(path) or value.getPath(path, default)`

Looks up a value inside nested maps and lists by a path such as "a.b.0.c" (numbers are list positions), or by a list of steps when a key contains a dot. With a default, a path that leads nowhere gives the default; without one it is an error that says where the path stopped. A key that is present with the value null is not missing.

```cel
{'a': {'b': [10, 20]}}.getPath('a.b.1') => 20
{'a': 1}.getPath('a.x.y', 'none') => 'none'
{'a.b': 5}.getPath(['a.b']) => 5
{'a': {}}.getPath('a.b') => error: stopped at "b"
```

#### `json.encode`

`json.encode(dyn) -> string`

Writes a value as compact JSON text with the keys in sorted order, so the same value always gives the same text. The text is also valid YAML (YAML contains JSON), so this is how to write YAML safely: build the value as a map and encode it, and never splice text into YAML by hand.

```cel
json.encode({'b': [1, 'x'], 'a': null}) => '{"a":null,"b":[1,"x"]}'
json.encode(1.5) => '1.5'
json.encode('a: b') => '"a: b"'
json.encode(0.0 / 0.0) => error: json.encode
```

#### `json.parse`

`json.parse(string) -> dyn`

Reads JSON text into values: maps, lists, text, numbers, true/false and null. A number written without a point or exponent is a whole number and must fit in 64 bits (a larger one is an error, never a rounded decimal); one written with a point or exponent is a decimal number, so 1.0 stays a decimal. An object that has the same key twice is an error, because readers disagree about which one wins. Anything that is not JSON is an error, as is text longer than the limit (and never more than 512 KiB) or nested deeper than 64 levels.

```cel
json.parse('{"a": [1, 2.5, null]}') == {'a': [1, 2.5, null]} => true
json.parse('"x"') => 'x'
type(json.parse('1.0')) == double => true
type(json.parse('10')) == int => true
json.parse('{oops') => error: not valid JSON
json.parse('1 2') => error: more than one
json.parse('{"a": 1, "a": 2}') => error: written twice
json.parse('9223372036854775808') => error: 64 bits
```

### Hashing

#### `sha256`

`bytes.sha256() -> string`

`string.sha256() -> string`

The SHA-256 fingerprint of text or bytes, as 64 lower-case hexadecimal characters.

```cel
'abc'.sha256() => 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad'
b'abc'.sha256() == 'abc'.sha256() => true
```

### Quoting for a shell

#### `shell.quote`

`shell.quote(string) -> string`

Text made safe to be one word of a command for a POSIX shell (sh, bash, dash, zsh): wrapped in single quotes, with each single quote inside written as '\''. The shell reads it back as exactly the same text, whatever it holds (spaces, $, quotes, new lines). It is for a word on its own, not for text that is already inside quotes of any kind, a here-document or a backquote, and not for PowerShell or cmd.exe, which quote differently. A word that begins with - can still be taken as an option by the program that gets it: put -- before it. Text with a zero byte in it is an error, since a shell cannot hold one. Prefer passing data as an argument or an environment value; use this only where a command line has to be built as text.

```cel
shell.quote('a b') => "'a b'"
shell.quote("it's") => "'it'\\''s'"
shell.quote('$(rm -rf /)') => "'$(rm -rf /)'"
shell.quote('') => "''"
shell.quote('a\x00b') => error: zero byte
```

### URLs

#### `url.encode`

`url.encode(string) -> string`

Text made safe to be one part of a URL, such as a query value: every character except letters, digits, - . _ ~ becomes %XX (a space is %20), so / ? & = # and the like cannot change the shape of the URL.

```cel
url.encode('a b&c=d/é') => 'a%20b%26c%3Dd%2F%C3%A9'
url.encode('') => ''
```

#### `url.encodePath`

`url.encodePath(string) -> string`

Text made safe to be a path in a URL: like url.encode, but each / stays, so the folders stay folders. A folder written . or .. is an error, since the server that reads the URL would change folder at it, and an empty folder (a // or a / at the start or the end) is kept as written, not tidied: some servers read // as /, so tidy the path with path.join first when that matters.

```cel
url.encodePath('a b/c?d') => 'a%20b/c%3Fd'
url.encodePath('a//b/') => 'a//b/'
url.encodePath('a/../b') => error: folder
```

#### `url.parse`

`url.parse(string) -> dyn`

Splits a URL into a map with scheme, host, port, path, query (a map from each name to the list of its values) and fragment, each written out the way it was sent, decoded. The URL must be absolute (have a scheme). A URL with a user name or password in it is an error, because it would be copied into logs.

```cel
url.parse('https://example.com:8443/a%20b?x=1&x=2#top').host => 'example.com'
url.parse('https://example.com:8443/a%20b?x=1&x=2#top').port => '8443'
url.parse('https://example.com/a%20b').path => '/a b'
url.parse('https://e.com/?x=1&x=2').query.x => ['1', '2']
url.parse('https://user:pw@example.com/') => error: user name or password
url.parse('/just/a/path') => error: scheme
```

### File paths

#### `path.base`

`path.base(string) -> string`

The last part of a path (the file name). A path that ends in / loses the slash first; an empty path gives ".".

```cel
path.base('a/b/c.txt') => 'c.txt'
path.base('a/b/') => 'b'
path.base('') => '.'
```

#### `path.dir`

`path.dir(string) -> string`

A path without its last part (the folder it is in), tidied. A path with no folder gives ".".

```cel
path.dir('a/b/c.txt') => 'a/b'
path.dir('c.txt') => '.'
path.dir('/c') => '/'
```

#### `path.ext`

`path.ext(string) -> string`

The ending of the file name from its last dot, dot included, or empty text if it has none.

```cel
path.ext('a/b.tar.gz') => '.gz'
path.ext('a/b') => ''
```

#### `path.inside`

`path.inside(string, string) -> bool`

True when the path is the folder or is inside it, once both are tidied (a path that is not absolute is taken as being in the folder). It works on the text only: no file is looked at, so a link in the real folders can still lead out of the folder. Use it on the result of path.join, or on a path that came from outside, before using the path.

```cel
path.inside('/work', 'a/b') => true
path.inside('/work', '/work/a') => true
path.inside('/work', '../etc') => false
path.inside('/work', '/work2/a') => false
path.inside('/work', '/work') => true
```

#### `path.join`

`path.join(list(string)) -> string`

Joins the parts of a path with /, then tidies the result: a // or a . goes. It works on the text only and never looks at any file. A part that goes up a folder (a .. anywhere in it) is an error, and so is a part after the first that starts with /, since either can take the path out of the folder it is meant to stay in (use path.dir to go up on purpose, and path.inside to check a path stays in a folder).

```cel
path.join(['a', 'b/', 'c']) => 'a/b/c'
path.join(['/a', 'b']) => '/a/b'
path.join([]) => ''
path.join(['a', '../c']) => error: goes up a folder
path.join(['a', '/etc']) => error: starts with /
```

### Versions

#### `semver.compare`

`semver.compare(string, string) -> int`

-1, 0 or 1 as the first version is lower than, equal to or higher than the second, by the semver rules: a prerelease is lower than its release, and build text is ignored.

```cel
semver.compare('1.2.10', '1.2.9') => 1
semver.compare('1.0.0-rc.1', '1.0.0') => -1
semver.compare('1.0.0+a', '1.0.0+b') => 0
semver.compare('1.0', '1.0.0') => error: not a version
```

#### `semver.parse`

`semver.parse(string) -> map(string, dyn)`

Reads a version such as "1.2.3", "v1.2.3-rc.1+build5" into a map of major, minor, patch, prerelease and build. A leading v is allowed. Anything that is not a full version is an error.

```cel
semver.parse('v1.2.3-rc.1+b5').minor => 2
semver.parse('1.2.3').prerelease => ''
semver.parse('1.2.3-rc.1').prerelease => 'rc.1'
semver.parse('1.2') => error: not a version
semver.parse('01.2.3') => error: not a version
```

#### `semver.satisfies`

`semver.satisfies(string, string) -> bool`

True when the version is inside the range. A range is comparators joined by spaces (all must hold) or by || (any set may hold): >=1.2.3 (a space may follow the operator), <2, =1.0.0, 1.2.x, *, ^1.2.3 (same major), ~1.2.3 (same minor), and 1.2.3 - 2.0.0. Numbers have no leading zero, a * or x may only end a version, a prerelease follows three numbers, build text is not allowed, and an empty range is an error: nothing is guessed. A prerelease version satisfies only a range that names a prerelease of the same x.y.z.

```cel
semver.satisfies('1.4.2', '^1.2.0') => true
semver.satisfies('2.0.0', '>=1.2.3 <2.0.0') => false
semver.satisfies('1.2.9', '~1.2.3 || >=3') => true
semver.satisfies('1.5.0-rc.1', '^1.2.0') => false
semver.satisfies('1.4.0', '>= 1.2.0 < 2.0.0') => true
semver.satisfies('1.0.0', '1.x.3') => error: not a version or a range
semver.satisfies('1.0.0', '^1.2.3-') => error: not a version or a range
semver.satisfies('1.0.0', '') => error: empty
semver.satisfies('3.1.0', '1.x') => false
semver.satisfies('1.0.0', '>>1') => error: range
```

### Glob patterns

#### `allMatch`

`list(string).allMatch(string) -> bool`

True when every text of the list matches the glob pattern, and true for an empty list.

```cel
['release/1', 'release/2'].allMatch('release/*') => true
['release/1', 'main'].allMatch('release/*') => false
[].allMatch('*') => true
```

#### `anyMatch`

`list(string).anyMatch(string) -> bool`

True when at least one text of the list matches the glob pattern (the dialect of globMatch). One pass over the list, so a long list of branch names is checked with one call, not a loop. The total of the lengths of the texts, times the length of the pattern, is limited.

```cel
['main', 'release/1.2'].anyMatch('release/*') => true
['main', 'dev'].anyMatch('release/*') => false
[].anyMatch('*') => false
```

#### `countMatch`

`list(string).countMatch(string) -> int`

How many texts of the list match the glob pattern.

```cel
['release/1', 'main', 'release/2'].countMatch('release/*') => 2
[].countMatch('*') => 0
```

#### `globMatch`

`string.globMatch(string) -> bool`

True when the whole text matches the pattern. * matches any run of characters except /, ** matches any run including /, **/ matches nothing or any folders (a run ending in /), ? matches one character other than /, [abc] and [a-z] match one of the characters (a leading ! or ^ means any other), and \ takes the next character literally. The dialect is exactly this, and nothing else: there are no {a,b} alternatives, no (a|b) groups and no ?(...), +(...) or !(...) forms, and the characters { } ( ) | in a pattern are an error rather than plain characters (write \{ to mean the character itself; to accept several patterns write one globMatch for each and join them with ||). A pattern that is not valid is an error.

```cel
'release/1.2'.globMatch('release/*') => true
'release/1/2'.globMatch('release/*') => false
'release/1/2'.globMatch('release/**') => true
'v7'.globMatch('v[0-9]') => true
'a.go'.globMatch('?.go') => true
'a*b'.globMatch('a\\*b') => true
'a'.globMatch('[a') => error: pattern
'a'.globMatch('{a,b}') => error: not supported
'a{b'.globMatch('a\\{b') => true
```

### Times and durations

#### `addMonths`

`timestamp.addMonths(int) -> timestamp`

Adds calendar months (negative to subtract), keeping the day of the month and the time; when the new month is shorter, the day becomes its last one.

```cel
timestamp('2024-01-31T10:00:00Z').addMonths(1) == timestamp('2024-02-29T10:00:00Z') => true
timestamp('2024-03-15T00:00:00Z').addMonths(-3) == timestamp('2023-12-15T00:00:00Z') => true
timestamp('9999-12-01T00:00:00Z').addMonths(1) => error: outside
```

#### `daysBetween`

`timestamp.daysBetween(timestamp) -> int`

The whole days (24 hours each) from one timestamp to another (negative when the second is earlier), cutting off the part of a day that is left.

```cel
timestamp('2024-03-01T00:00:00Z').daysBetween(timestamp('2024-03-11T23:00:00Z')) => 10
timestamp('2024-03-11T00:00:00Z').daysBetween(timestamp('2024-03-01T00:00:00Z')) => -10
```

#### `duration`

`duration(duration) -> duration`

`duration(string) -> duration`

A length of time from text such as "90s", "1h30m" or "250ms". Anything else is an error.

```cel
duration('1h30m') == duration('5400s') => true
duration('soon') => error: not a length of time
```

#### `formatTime`

`timestamp.formatTime(string) -> string`

Writes a timestamp as text in UTC using % codes: %Y year, %y two-digit year, %m month, %d day, %H hour, %M minute, %S second, %L milliseconds, %j day of year, %a and %A weekday, %b and %B month name, %p AM/PM, %I hour 1-12, %s seconds since 1970, %z and %Z the zone (always +0000 and UTC), %F date, %T time, %% a percent sign. Any other code is an error.

```cel
timestamp('2024-03-01T09:05:07Z').formatTime('%Y-%m-%d %H:%M') => '2024-03-01 09:05'
timestamp('2024-03-01T09:05:07Z').formatTime('%a %b %e') => 'Fri Mar 1'
timestamp('2024-03-01T09:05:07Z').formatTime('%F %T') => '2024-03-01 09:05:07'
timestamp(0).formatTime('%Q') => error: unknown code
```

#### `getDate`

`timestamp.getDate() -> int`

`timestamp.getDate(string) -> int`

The day of the month of a timestamp, counted from 1.

```cel
timestamp('2024-03-01T10:20:30Z').getDate() => 1
```

#### `getDayOfMonth`

`timestamp.getDayOfMonth() -> int`

`timestamp.getDayOfMonth(string) -> int`

The day of the month of a timestamp, counted from 0.

```cel
timestamp('2024-03-01T10:20:30Z').getDayOfMonth() => 0
```

#### `getDayOfWeek`

`timestamp.getDayOfWeek() -> int`

`timestamp.getDayOfWeek(string) -> int`

The day of the week of a timestamp, Sunday is 0.

```cel
timestamp('2024-03-01T10:20:30Z').getDayOfWeek() => 5
```

#### `getDayOfYear`

`timestamp.getDayOfYear() -> int`

`timestamp.getDayOfYear(string) -> int`

The day of the year of a timestamp, counted from 0.

```cel
timestamp('2024-03-01T10:20:30Z').getDayOfYear() => 60
```

#### `getFullYear`

`timestamp.getFullYear() -> int`

`timestamp.getFullYear(string) -> int`

The year of a timestamp (UTC, or in the time zone named in the argument).

```cel
timestamp('2024-03-01T10:20:30Z').getFullYear() => 2024
```

#### `getHours`

`duration.getHours() -> int`

`timestamp.getHours() -> int`

`timestamp.getHours(string) -> int`

The hour of a timestamp (0 to 23), or the whole hours of a duration.

```cel
timestamp('2024-03-01T10:20:30Z').getHours() => 10
duration('150m').getHours() => 2
```

#### `getMilliseconds`

`duration.getMilliseconds() -> int`

`timestamp.getMilliseconds() -> int`

`timestamp.getMilliseconds(string) -> int`

The milliseconds part of a timestamp, or the whole milliseconds of a duration.

```cel
timestamp('2024-03-01T10:20:30.250Z').getMilliseconds() => 250
duration('1500ms').getMilliseconds() => 1500
```

#### `getMinutes`

`duration.getMinutes() -> int`

`timestamp.getMinutes() -> int`

`timestamp.getMinutes(string) -> int`

The minute of a timestamp (0 to 59), or the whole minutes of a duration.

```cel
timestamp('2024-03-01T10:20:30Z').getMinutes() => 20
duration('150m').getMinutes() => 150
```

#### `getMonth`

`timestamp.getMonth() -> int`

`timestamp.getMonth(string) -> int`

The month of a timestamp, counted from 0 (January is 0).

```cel
timestamp('2024-03-01T10:20:30Z').getMonth() => 2
```

#### `getSeconds`

`duration.getSeconds() -> int`

`timestamp.getSeconds() -> int`

`timestamp.getSeconds(string) -> int`

The second of a timestamp (0 to 59), or the whole seconds of a duration.

```cel
timestamp('2024-03-01T10:20:30Z').getSeconds() => 30
duration('2m').getSeconds() => 120
```

#### `hoursBetween`

`timestamp.hoursBetween(timestamp) -> int`

The whole hours from one timestamp to another (negative when the second is earlier), cutting off the part of an hour that is left.

```cel
timestamp('2024-03-01T00:00:00Z').hoursBetween(timestamp('2024-03-02T06:30:00Z')) => 30
timestamp('2024-03-02T00:00:00Z').hoursBetween(timestamp('2024-03-01T22:30:00Z')) => -1
```

#### `parseTime`

`string.parseTime(string) -> timestamp`

Reads text written in a layout into a timestamp in UTC. The layout uses the codes of formatTime that can be read back: %Y (4 digits), %m, %d, %H, %M, %S (2 digits each), %L (3 digits, milliseconds), %b and %B (English month name), %z (Z, +hh:mm or +hhmm), %F, %T and %%. The year, month and day are required; the time of day defaults to midnight. Every character must match, the whole text must be used, and a day that does not exist (30 February) is an error.

```cel
'2024-03-01 09:05'.parseTime('%Y-%m-%d %H:%M') == timestamp('2024-03-01T09:05:00Z') => true
'01 Mar 2024'.parseTime('%d %b %Y') == timestamp('2024-03-01T00:00:00Z') => true
'2024-03-01T09:05:00+02:00'.parseTime('%FT%T%z') == timestamp('2024-03-01T07:05:00Z') => true
'2024-02-30'.parseTime('%F') => error: no 30th
'2024-03-01 x'.parseTime('%F') => error: more after
'2024/03/01'.parseTime('%F') => error: does not match
```

#### `timestamp`

`timestamp(int) -> timestamp`

`timestamp(string) -> timestamp`

`timestamp(timestamp) -> timestamp`

A moment from RFC 3339 text such as "2024-03-01T10:00:00Z", or from seconds since 1970. Any other text is an error.

```cel
timestamp('2024-03-01T10:00:00Z').getFullYear() => 2024
timestamp(0) == timestamp('1970-01-01T00:00:00Z') => true
timestamp('2024-03-01') => error: not a time
```

#### `truncate`

`timestamp.truncate(duration) -> timestamp`

Rounds a timestamp down to a whole multiple of a duration, counted from midnight UTC on 1 January of year 1 (so 1h, 24h and 1m give the hour, day and minute starts). The duration must be above zero.

```cel
timestamp('2024-03-01T09:05:07Z').truncate(duration('1h')) == timestamp('2024-03-01T09:00:00Z') => true
timestamp('2024-03-01T09:05:07Z').truncate(duration('24h')) == timestamp('2024-03-01T00:00:00Z') => true
timestamp(0).truncate(duration('0s')) => error: above zero
```

### Optional values

#### `hasValue`

`optional(V).hasValue() -> bool`

`optional(V).hasValue(V) -> bool`

True when the optional value holds something.

```cel
optional.of(1).hasValue() => true
```

#### `optFlatMap`

`optional.optFlatMap(x, calculation)`

Like optMap, for a calculation that itself gives an optional value.

```cel
optional.of({'a': 1}).optFlatMap(m, m.?a).value() => 1
```

#### `optMap`

`optional.optMap(x, calculation)`

Applies a calculation to what an optional value holds; an empty one stays empty.

```cel
optional.of(2).optMap(x, x * 10).value() => 20
```

#### `optional.none`

`optional.none() -> optional(V)`

An optional value that holds nothing.

```cel
optional.none().hasValue() => false
```

#### `optional.of`

`optional.of(V) -> optional(V)`

An optional value that holds the value.

```cel
optional.of(1).value() => 1
```

#### `optional.ofNonZeroValue`

`optional.ofNonZeroValue(V) -> optional(V)`

Holds the value unless it is empty, zero or false.

```cel
optional.ofNonZeroValue('').hasValue() => false
optional.ofNonZeroValue('a').value() => 'a'
```

#### `optional.unwrap`

`optional.unwrap(list(optional(V))) -> list(V)`

The values held in a list of optional values, leaving out the empty ones.

```cel
optional.unwrap([optional.of(1), optional.none()]) => [1]
```

#### `or`

`optional(V).or(optional(V)) -> optional(V)`

This optional value if it holds something, otherwise the other one.

```cel
optional.none().or(optional.of(2)).value() => 2
```

#### `orValue`

`optional(V).orValue(V) -> V`

What the optional value holds, or the default when it holds nothing.

```cel
optional.none().orValue(5) => 5
{'a': 1}.?b.orValue(0) => 0
```

#### `unwrapOpt`

`list(optional(V)).unwrapOpt() -> list(V)`

The same as optional.unwrap, written on the list.

```cel
[optional.of(1), optional.none()].unwrapOpt() => [1]
```

#### `value`

`optional(V).value() -> V`

What the optional value holds. An empty optional value is an error.

```cel
optional.of(1).value() => 1
optional.none().value() => error: optional
```

### Loops and names

#### `all`

`list.all(item, condition)  map.all(key, condition)  all(i, v, condition)`

True when the condition holds for every item of a list (or key of a map). With two names: index and item, or key and value.

```cel
[1, 2, 3].all(n, n > 0) => true
{'a': 1}.all(k, v, v > 0) => true
```

#### `cel.bind`

`cel.bind(name, value, expression)`

Names a calculated value so it can be used more than once.

```cel
cel.bind(n, 3 * 4, n + n) => 24
```

#### `exists`

`list.exists(item, condition)`

True when the condition holds for at least one item.

```cel
[1, 2, 3].exists(n, n > 2) => true
[5, 6].exists(i, v, i == 1 && v == 6) => true
```

#### `existsOne`

`x.existsOne(i, v, condition)`

The same as exists_one, written with two names (index and item, or key and value).

```cel
[1, 2, 3].existsOne(i, v, v > 2) => true
```

#### `exists_one`

`list.exists_one(item, condition)`

True when the condition holds for exactly one item.

```cel
[1, 2, 3].exists_one(n, n > 2) => true
```

#### `filter`

`list.filter(item, condition)`

The items for which the condition holds.

```cel
[1, 2, 3, 4].filter(n, n % 2 == 0) => [2, 4]
```

#### `fold`

`list.fold(total, start, item, next)`

Carries a value along a list or map: the name given first holds the value so far, starting at the second argument; for each item (named by the third argument) the last argument gives the next value; the answer is the value at the end. It visits each item once, in order (a map in key order), so its cost is bounded by the size of the list and the limits apply to the value it builds.

```cel
[1, 2, 3].fold(total, 0, n, total + n) => 6
['a', 'b'].fold(s, '', x, s + x) => 'ab'
[3, 1, 2].fold(best, 0, n, n > best ? n : best) => 3
```

#### `map`

`list.map(item, calculation)  list.map(item, condition, calculation)`

A list of what a calculation gives for each item; a second form keeps only the items that pass a condition.

```cel
[1, 2, 3].map(n, n * n) => [1, 4, 9]
[1, 2, 3, 4].map(n, n % 2 == 0, n * 10) => [20, 40]
```

#### `transformList`

`x.transformList(i, v, calculation)`

Like map, with two names (index and item, or key and value), and an optional condition before the calculation.

```cel
['a', 'b'].transformList(i, v, v + string(i)) => ['a0', 'b1']
{'a': 1, 'b': 2}.transformList(k, v, v > 1, k) => ['b']
```

#### `transformMap`

`x.transformMap(k, v, calculation)`

A map with the same keys and a calculated value for each.

```cel
{'a': 1, 'b': 2}.transformMap(k, v, v * 10) => {'a': 10, 'b': 20}
```

#### `transformMapEntry`

`x.transformMapEntry(k, v, {newKey: newValue})`

A map built from one single-entry map per item, for changing keys as well as values.

```cel
{'a': 1}.transformMapEntry(k, v, {k + '!': v + 1}) => {'a!': 2}
```
