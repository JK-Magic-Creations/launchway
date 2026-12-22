// Package jobtest helps the tests of the parts that queue jobs read what they asked of the queue.
package jobtest

import (
	"reflect"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
)

// DedupKeyOf is the deduplication key the options of a job carry, or "" when none does: what a queue folds a second waiting job of the
// kind into. An option is a function of the queue's own settings, whose type this package cannot name, so it is applied to a settings value
// of that type made here and the field the key is kept in is read.
func DedupKeyOf(opts []jobs.Option) string {
	for _, opt := range opts {
		if key := keyOf(opt); key != "" {
			return key
		}
	}
	return ""
}

func keyOf[S any](opt func(*S)) string {
	var settings S
	opt(&settings)
	v := reflect.ValueOf(&settings).Elem()
	for i := range v.NumField() {
		if v.Type().Field(i).Name == "dedup" && v.Field(i).Kind() == reflect.Pointer && !v.Field(i).IsNil() {
			return v.Field(i).Elem().String()
		}
	}
	return ""
}
