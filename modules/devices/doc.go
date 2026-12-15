// Package devices is the device management module: the records of the phones, tablets, laptops and desktop workstations an
// Organization manages or tracks. This first part holds the records only: devices with their identifiers, facts (each with its
// source and the time it was seen) and enrollment history, configuration profiles with their immutable versions, targets, and
// the assignments of profile versions to targets. Nothing here reaches a device or sends anything to one.
//
// Every function that works for an Organization takes the unit of work the kernel made for it, and every change is recorded in
// the same transaction. A name or a label in a record is kept in the clear, so none of them may hold a secret, and the module
// holds no column that needs to be sealed.
package devices
