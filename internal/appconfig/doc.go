// Package appconfig is the model of an application's configuration: typed
// settings kept for each application in each environment (and, where it
// matters, each zone), the rules a value must satisfy, which layer wins for a
// place, what differs between two environments, how a set of values is
// written for each kind of runtime, and whether what runs still matches what
// Launchway holds. It has no database and no network: internal/configstore
// keeps the settings and the changes made to them, and internal/api serves
// them.
//
// A setting is one of two kinds. A static setting is delivered to the
// application's runtime (a file, an environment, a ConfigMap) and is read
// when the application starts or reloads. A live setting is also served
// through the OpenFeature protocols as a value, so a running application
// reads it without a restart. A secret is never a value here: a setting of
// type secret holds a reference to where the secret lives, and nothing in
// this package or its store ever holds the secret itself.
package appconfig
